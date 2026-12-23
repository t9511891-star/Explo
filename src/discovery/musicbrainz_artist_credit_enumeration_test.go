package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestEnumerateArtistCreditReturnsEveryVerifiedContiguousGrouping(t *testing.T) {
	verified := map[string]string{
		"A": "mbid-a",
		"B": "mbid-b",
		"C": "mbid-c",
		"B & C": "mbid-bc",
		"A & B": "mbid-ab",
	}
	lookup := func(_ context.Context, name string) (*ArtistCreditMember,error) {
		id,ok:=verified[name]
		if !ok{return nil,nil}
		return &ArtistCreditMember{Name:name,MBID:id,SortName:"Sort "+name},nil
	}
	candidates,complete,reason:=enumerateArtistCreditWithLookup(context.Background(),"A & B & C",lookup)
	if !complete||reason!=""{t.Fatalf("research should complete, reason=%q",reason)}
	if len(candidates)!=3{t.Fatalf("expected all three complete partitions, got %#v",candidates)}
	seen:=map[string]bool{}
	for _,candidate:=range candidates{
		names:=make([]string,len(candidate.Artists))
		for i,artist:=range candidate.Artists{
			names[i]=artist.Name
			if artist.MBID==""||artist.SortName==""{t.Fatalf("missing MusicBrainz identity evidence: %#v",artist)}
		}
		seen[strings.Join(names,"|")]=true
	}
	for _,want:=range []string{"A|B & C","A|B|C","A & B|C"}{
		if !seen[want]{t.Fatalf("missing complete alternative %q in %#v",want,seen)}
	}
}

func TestEnumerateArtistCreditRanksExactWholeCreditAndPreservesJoinPhrase(t *testing.T) {
	lookup := func(_ context.Context,name string)(*ArtistCreditMember,error){
		switch name{
		case "MYTH & ROID": return &ArtistCreditMember{Name:name,MBID:"mbid-whole"},nil
		case "MYTH": return &ArtistCreditMember{Name:name,MBID:"mbid-myth"},nil
		case "ROID": return &ArtistCreditMember{Name:name,MBID:"mbid-roid"},nil
		default:return nil,nil
		}
	}
	candidates,complete,reason:=enumerateArtistCreditWithLookup(context.Background(),"MYTH & ROID",lookup)
	if !complete||reason!=""{t.Fatalf("research should complete: %q",reason)}
	if len(candidates)!=2{t.Fatalf("expected exact and segmented candidates, got %d",len(candidates))}
	if !candidates[0].ExactMatch||len(candidates[0].Artists)!=1||candidates[0].Artists[0].MBID!="mbid-whole"{t.Fatalf("whole-credit match was not ranked first: %#v",candidates[0])}
	alternative:=candidates[1]
	if alternative.Artists[0].JoinPhrase!=" & "{t.Fatalf("original join phrase was not preserved: %#v",alternative.Artists)}
	if alternative.Artists[0].Role!="primary"||alternative.Artists[1].Role!="contributor"{t.Fatalf("unexpected roles: %#v",alternative.Artists)}
}

func TestEnumerateArtistCreditDiscardsAllCandidatesWhenProviderFails(t *testing.T) {
	lookup := func(_ context.Context,name string)(*ArtistCreditMember,error){
		switch name{
		case "A": return &ArtistCreditMember{Name:name,MBID:"mbid-a"},nil
		case "B & C": return nil,errors.New("MusicBrainz HTTP 503")
		default:return nil,nil
		}
	}
	candidates,complete,reason:=enumerateArtistCreditWithLookup(context.Background(),"A & B & C",lookup)
	if complete||len(candidates)!=0||!strings.Contains(reason,"503"){t.Fatalf("provider outage must not return partial alternatives: candidates=%#v complete=%v reason=%q",candidates,complete,reason)}
}

func TestEnumerateArtistCreditRejectsEmptySegments(t *testing.T) {
	lookup:=func(context.Context,string)(*ArtistCreditMember,error){return nil,nil}
	candidates,complete,reason:=enumerateArtistCreditWithLookup(context.Background(),"A & ",lookup)
	if complete||len(candidates)!=0||!strings.Contains(reason,"empty segment"){t.Fatalf("expected invalid empty segment, got %#v %v %q",candidates,complete,reason)}
}


func TestEnumerateArtistCreditKeepsCompactPlusSuffixInArtistName(t *testing.T) {
	lookedUp := make([]string, 0)
	lookup := func(_ context.Context, name string) (*ArtistCreditMember, error) {
		lookedUp = append(lookedUp, name)
		switch name {
		case "Aiobahn +81":
			return &ArtistCreditMember{Name: name, MBID: "mbid-aiobahn-plus81"}, nil
		case "DEMONDICE":
			return &ArtistCreditMember{Name: name, MBID: "mbid-demondice"}, nil
		default:
			return nil, nil
		}
	}
	candidates, complete, reason := enumerateArtistCreditWithLookup(context.Background(), "Aiobahn +81 & DEMONDICE", lookup)
	if !complete || reason != "" {
		t.Fatalf("artist credit research incomplete: %q", reason)
	}
	found := false
	for _, candidate := range candidates {
		if len(candidate.Artists) == 2 && candidate.Artists[0].Name == "Aiobahn +81" && candidate.Artists[1].Name == "DEMONDICE" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected Aiobahn +81 to remain one artist and DEMONDICE to be the second; candidates=%#v", candidates)
	}
	for _, name := range lookedUp {
		if name == "Aiobahn" || name == "81" {
			t.Fatalf("compact +81 suffix was incorrectly split into an artist segment: lookups=%#v", lookedUp)
		}
	}
}


func TestEnumerateArtistCreditHasStrictLookupBudget(t *testing.T) {
	calls := 0
	lookup := func(_ context.Context, name string) (*ArtistCreditMember, error) {
		calls++
		return nil, nil
	}
	credit := "A & B & C & D & E & F & G"
	candidates, complete, reason := enumerateArtistCreditWithLookup(context.Background(), credit, lookup)
	if complete || len(candidates) != 0 || !strings.Contains(reason, "safe automatic limit") {
		t.Fatalf("expected over-limit credit to be rejected safely: candidates=%#v complete=%v reason=%q", candidates, complete, reason)
	}
	if calls != 0 {
		t.Fatalf("over-limit credit issued %d provider lookups before rejection", calls)
	}
}

func TestEnumerateArtistCreditDoesNotExceedLookupBudget(t *testing.T) {
	calls := 0
	lookup := func(_ context.Context, name string) (*ArtistCreditMember, error) {
		calls++
		return nil, nil
	}
	_, complete, _ := enumerateArtistCreditWithLookup(context.Background(), "A & B & C & D & E & F", lookup)
	if !complete { t.Fatal("six-segment credit should complete within the bounded budget") }
	if calls > 24 { t.Fatalf("issued %d lookups; budget is 24", calls) }
}
