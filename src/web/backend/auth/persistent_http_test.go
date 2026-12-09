package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"explo/src/web/backend/tenant"
)

type testAccounts struct { user User; err error }
func (s testAccounts) FindByUsername(_ context.Context, username string) (User,error) {
	if s.err!=nil { return User{},s.err }
	if username!=NormalizeUsername(s.user.Username) { return User{},ErrAccountNotFound }
	return s.user,nil
}

type testSessions struct { records map[string]PersistentSession; csrf map[string]string }
func newTestSessions()*testSessions{return &testSessions{records:map[string]PersistentSession{},csrf:map[string]string{}}}
func(s *testSessions)Create(_ context.Context,token,csrf,userID string,expires time.Time)error{
	s.records[token]=PersistentSession{UserID:userID,Username:"tester",Role:"admin",ProvisioningState:"ready",ExpiresAt:expires};s.csrf[token]=csrf;return nil
}
func(s *testSessions)Load(_ context.Context,token string)(PersistentSession,error){
	v,ok:=s.records[token];if !ok||time.Now().After(v.ExpiresAt){return PersistentSession{},errors.New("invalid session")};return v,nil
}
func(s *testSessions)ValidateCSRF(_ context.Context,token,csrf string)(string,error){
	v,ok:=s.records[token];if !ok||s.csrf[token]!=csrf||csrf==""{return "",errors.New("invalid csrf")};return v.UserID,nil
}
func(s *testSessions)Revoke(_ context.Context,token string)error{delete(s.records,token);delete(s.csrf,token);return nil}

func TestPersistentLoginCreatesHttpOnlySessionAndCSRF(t *testing.T){
	hash,err:=HashPassword("a-very-long-password");if err!=nil{t.Fatal(err)}
	sessions:=newTestSessions()
	a:=&PersistentAuth{Accounts:testAccounts{user:User{ID:"user-a",Username:"tester",PasswordHash:hash,Role:"admin",Enabled:true}},Sessions:sessions}
	form:=url.Values{"username":{"tester"},"password":{"a-very-long-password"}}
	req:=httptest.NewRequest(http.MethodPost,"/api/ui/login",strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type","application/x-www-form-urlencoded")
	rec:=httptest.NewRecorder()
	a.LoginHandler(rec,req)
	if rec.Code!=http.StatusOK{t.Fatalf("login status %d: %s",rec.Code,rec.Body.String())}
	var sessionCookie,csrfCookie *http.Cookie
	for _,c:=range rec.Result().Cookies(){if c.Name==DefaultSessionCookie{sessionCookie=c};if c.Name=="explo_csrf"{csrfCookie=c}}
	if sessionCookie==nil||!sessionCookie.HttpOnly{t.Fatal("missing HttpOnly session cookie")}
	if csrfCookie==nil||csrfCookie.HttpOnly{t.Fatal("missing readable CSRF cookie")}
	if _,ok:=sessions.records[sessionCookie.Value];!ok{t.Fatal("session was not persisted")}
}

func TestPersistentMiddlewareRequiresValidCSRFForMutation(t *testing.T){
	sessions:=newTestSessions()
	_ = sessions.Create(context.Background(),"opaque-token","csrf-value","user-a",time.Now().Add(time.Hour))
	a:=&PersistentAuth{Sessions:sessions}
	protected:=a.Middleware(a.RequireIdentity(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		id,ok:=IdentityFromContext(r.Context());if !ok||id.UserID!="user-a"{t.Error("verified identity missing")}
		w.WriteHeader(http.StatusNoContent)
	})))
	req:=httptest.NewRequest(http.MethodPost,"/protected",nil)
	req.AddCookie(&http.Cookie{Name:DefaultSessionCookie,Value:"opaque-token"})
	req.Header.Set("X-CSRF-Token", "csrf-value")
	rec:=httptest.NewRecorder();protected.ServeHTTP(rec,req)
	if rec.Code!=http.StatusNoContent{t.Fatalf("valid request status %d",rec.Code)}

	req=httptest.NewRequest(http.MethodPost,"/protected",nil)
	req.AddCookie(&http.Cookie{Name:DefaultSessionCookie,Value:"opaque-token"})
	rec=httptest.NewRecorder();protected.ServeHTTP(rec,req)
	if rec.Code!=http.StatusForbidden{t.Fatalf("missing CSRF status %d",rec.Code)}
}

type rejectingTenantResolver struct { calls int }

func (r *rejectingTenantResolver) Resolve(context.Context, string, string) (tenant.Environment, string, error) {
	r.calls++
	return tenant.Environment{}, "", errors.New("administrator must not be resolved as a tenant")
}

func TestPersistentMiddlewareSkipsTenantResolutionForAdmin(t *testing.T) {
	sessions := newTestSessions()
	if err := sessions.Create(context.Background(), "admin-session", "admin-csrf", "admin-id", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	resolver := &rejectingTenantResolver{}
	a := &PersistentAuth{Sessions: sessions, TenantResolver: resolver}
	handler := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := IdentityFromContext(r.Context())
		if !ok || identity.Role != "admin" || identity.ProvisioningState != "admin" {
			t.Fatalf("unexpected administrator identity: %#v, %v", identity, ok)
		}
		if _, err := tenant.FromContext(r.Context()); err == nil {
			t.Fatal("administrator unexpectedly received a tenant context")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/admin", nil)
	request.AddCookie(&http.Cookie{Name: DefaultSessionCookie, Value: "admin-session"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("administrator request status %d: %s", response.Code, response.Body.String())
	}
	if resolver.calls != 0 {
		t.Fatalf("tenant resolver was called %d times for administrator", resolver.calls)
	}
}

func TestPersistentMiddlewareRejectsMissingIdentity(t *testing.T){
	a:=&PersistentAuth{Sessions:newTestSessions()}
	protected:=a.RequireIdentity(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusNoContent)}))
	rec:=httptest.NewRecorder();protected.ServeHTTP(rec,httptest.NewRequest(http.MethodGet,"/protected",nil))
	if rec.Code!=http.StatusUnauthorized{t.Fatalf("status %d",rec.Code)}
}
