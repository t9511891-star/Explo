package backend

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"explo/src/web/backend/auth"
	"explo/src/web/backend/playlist"
	"explo/src/web/backend/run"
	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"
)

func (s *Server) registerRoutes() {
	distFS, indexHTML := spaFS()
	fileServer := http.FileServer(http.FS(distFS))

	// SPA fallback: serve static assets when they exist, otherwise serve index.html.
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path != "" {
			if _, err := fs.Stat(distFS, path); err == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, err := w.Write(indexHTML); err != nil {
			slog.Error("failed writing to http", "msg", err.Error())
		}
	})

	s.registerAuthRoutes()
	s.registerSettingRoutes()
	s.registerPlaylistRoutes()
	if s.persistentAuth != nil {
		s.mux.Handle("GET /api/ui/navidrome/cover-art", s.auth(s.handleNavidromeCoverArt))
		s.mux.Handle("GET /api/ui/navidrome/playlists", s.auth(s.handleNavidromePlaylists))
		s.mux.Handle("GET /api/ui/navidrome/playlists/{id}", s.auth(s.handleNavidromePlaylistDetail))
		s.mux.Handle("GET /api/ui/navidrome/search", s.auth(s.handleNavidromePlaylistSearch))
		s.mux.Handle("POST /api/ui/navidrome/playlists", s.auth(s.handleCreateNavidromePlaylist))
		s.mux.Handle("PATCH /api/ui/navidrome/playlists/{id}", s.auth(s.handleUpdateNavidromePlaylist))
		s.mux.Handle("DELETE /api/ui/navidrome/playlists/{id}", s.auth(s.handleDeleteNavidromePlaylist))
	}
	s.registerRunRoutes()
	if s.persistentAuth != nil {
		s.mux.Handle("GET /api/ui/music/catalog", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleListTracks(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/album-repair/candidates", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumRepairCandidates(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/album-repair/verified-ledger", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleVerifiedReleaseRepairCandidates(w, r, env) }
		})))
		s.mux.Handle("POST /api/ui/music/catalog/album-repair/scan", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumRepairScan(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/album-repair/groups", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumRepairGroups(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/album-repair/tracks", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumRepairTracks(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/album-repair/covers", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleCoverSongCandidates(w, r, env) }
		})))
		s.mux.Handle("POST /api/ui/music/catalog/album-repair/covers", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleSaveCoverSongRelation(w, r, env) }
		})))
		s.mux.Handle("POST /api/ui/music/catalog/album-repair/covers/verification", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleCoverSongVerification(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/album-repair/release", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumReleaseReview(w, r, env) }
		})))
		s.mux.Handle("POST /api/ui/music/catalog/album-repair/verification", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumReleaseVerification(w, r, env) }
		})))
		s.mux.Handle("POST /api/ui/music/catalog/album-repair/verified-metadata-imprinted", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleVerifiedMetadataImprint(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/detail", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleDetail(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/album-metadata-targets", s.auth(s.handleAlbumMetadataTargets))
		s.mux.Handle("POST /api/ui/music/catalog/delete", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleDeleteTrack(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/purge-preview", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandlePurgePreview(w, r, env) }
		})))
		s.mux.Handle("POST /api/ui/music/catalog/purge-non-curated", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandlePurgeNonCurated(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/deleted-history", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleDeletedTrackHistory(w, r, env) }
		})))
		s.mux.Handle("POST /api/ui/music/catalog/curate", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleCurateTrack(w, r, env) }
		})))
		s.mux.Handle("POST /api/ui/music/catalog/uncurate", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleUncurateTrack(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/artwork", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleArtwork(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/artist-name-preferences", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) { manager.HandleArtistNamePreferences(w, r, env) } })))
		s.mux.Handle("POST /api/ui/music/catalog/artist-name-preferences", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) { manager.HandleArtistNamePreferences(w, r, env) } })))
		s.mux.Handle("DELETE /api/ui/music/catalog/artist-name-preferences", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) { manager.HandleArtistNamePreferences(w, r, env) } })))
		s.mux.Handle("GET /api/ui/music/catalog/album-name-preferences", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumNamePreferences(w, r, env) } })))
		s.mux.Handle("POST /api/ui/music/catalog/album-name-preferences", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumNamePreferences(w, r, env) } })))
		s.mux.Handle("GET /api/ui/music/catalog/artist-duplicates", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) { manager.HandleArtistDuplicateList(w, r, env) } })))
		s.mux.Handle("POST /api/ui/music/catalog/artist-duplicates/reconcile", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) { manager.HandleArtistDuplicateReconcile(w, r, env) } })))
		s.mux.Handle("GET /api/ui/music/catalog/album-duplicates", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumDuplicateList(w, r, env) } })))
		s.mux.Handle("POST /api/ui/music/catalog/album-duplicates/reconcile", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) { manager.HandleAlbumDuplicateReconcile(w, r, env) } })))
		s.mux.Handle("POST /api/ui/music/catalog/scan", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleStartScan(w, r, env) }
		})))
		s.mux.Handle("POST /api/ui/music/catalog/reindex", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleStartReindex(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/reindex", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleReindexStatus(w, r, env) }
		})))
		s.mux.Handle("GET /api/ui/music/catalog/scan", s.auth(s.catalogHandler(func(manager *catalog.Manager, env tenant.Environment) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { manager.HandleScanStatus(w, r, env) }
		})))
	}

	s.registerMetadataRepairRoutes()
	s.mux.Handle("GET /api/ui/metadata/repair/artwork", s.auth(s.handleMetadataRepairArtwork))
	s.mux.Handle("POST /api/ui/metadata/repair/folders/scan", s.auth(s.handleFolderRepairScan))
	s.mux.Handle("POST /api/ui/metadata/repair/folders/apply", s.auth(s.handleFolderRepairApply))
	s.mux.Handle("GET /api/ui/metadata/repair/folders/artwork", s.auth(s.handleFolderRepairArtwork))
	s.mux.Handle("GET /api/ui/metadata/repair/browse", s.auth(s.handleMetadataRepairBrowse))
	s.mux.Handle("POST /api/ui/library/integrity/scan", s.auth(s.handleLibraryIntegrityScan))
	s.registerMiscRoutes()

}

func (s *Server) registerAuthRoutes() {
	if s.cfg.ControlDBDSN != "" {
		if s.persistentAuth != nil {
			s.mux.Handle("POST /api/ui/logout", s.identityAuth(s.persistentAuth.LogoutHandler))
			s.mux.Handle("POST /api/ui/account/password", s.identityAuth(s.persistentAuth.ChangePasswordHandler))
			s.mux.HandleFunc("GET /api/ui/csrf", s.persistentAuth.CSRFHandler)
			s.mux.HandleFunc("POST /api/ui/login", s.persistentAuth.LoginHandler)
			s.mux.HandleFunc("POST /api/ui/setup/first-admin", s.persistentAuth.FirstAdminHandler)
			legacyMusicRootGone := func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "personal music folders are created automatically during account provisioning", http.StatusGone)
		}
		s.mux.Handle("GET /api/ui/setup/music-roots", s.identityAuth(legacyMusicRootGone))
		s.mux.Handle("POST /api/ui/setup/music-root", s.identityAuth(legacyMusicRootGone))
		s.mux.Handle("POST /api/ui/setup/initialize", s.identityAuth(func(w http.ResponseWriter, r *http.Request) {
				identity, ok := auth.IdentityFromContext(r.Context())
				if !ok {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				if identity.Role != "admin" {
					http.Error(w, "administrator access required", http.StatusForbidden)
					return
				}
				http.Error(w, "administrator accounts do not have personal tenant setup", http.StatusGone)
			}))
			s.mux.HandleFunc("GET /api/ui/auth/status", s.persistentAuth.StatusHandler)
			s.mux.HandleFunc("GET /api/ui/setup-status", (auth.SQLAccountStore{DB:s.controlDB}).SetupStatusHandler)
			adminAccounts := auth.AdminAccountsHandler{
				Accounts: auth.SQLAccountStore{DB: s.controlDB},
				ValidateUsername: func(ctx context.Context, username string) error {
					if s.setupHandler == nil || s.setupHandler.Service == nil || s.setupHandler.Service.Allocations == nil {
						return nil
					}
					return s.setupHandler.Service.Allocations.ValidateMusicFolderName(ctx, "", username)
				},
				OnDisabled: s.stopTenant,
				OnEnabled: s.registerTenantJobsForUser,
			}
			s.mux.Handle("GET /api/ui/admin/users", s.identityAuth(adminAccounts.ServeHTTP))
			s.mux.Handle("POST /api/ui/admin/users", s.identityAuth(adminAccounts.ServeHTTP))
			s.mux.Handle("PATCH /api/ui/admin/users/{id}/enabled", s.identityAuth(adminAccounts.ServeHTTP))
			s.mux.Handle("POST /api/ui/admin/users/provision", s.identityAuth(func(w http.ResponseWriter, r *http.Request) {
				if s.setupHandler == nil {
					http.Error(w, "database provisioning is not configured", http.StatusServiceUnavailable)
					return
				}
				s.setupHandler.ProvisionUser(w, r)
			}))
			return
		}
		s.mux.HandleFunc("GET /api/ui/auth/status", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "authentication unavailable", http.StatusServiceUnavailable)
		})
		return
	}
	s.mux.Handle("POST /api/ui/logout", s.auth(s.authStore.HandleLogout))
	s.mux.HandleFunc("GET /api/ui/csrf", s.authStore.HandleCSRF)
	s.mux.HandleFunc("POST /api/ui/login", s.authStore.HandleLogin)
	s.mux.HandleFunc("GET /api/ui/auth/status", s.authStore.HandleAuthStatus)
}

// personalSettings prevents deployment administrators from reaching
// tenant-only settings endpoints in multi-user mode.
func (s *Server) personalSettings(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.TenantMode && !tenant.IsRequestScoped(r.Context()) {
			http.Error(w, "personal settings are available only to tenant users", http.StatusForbidden)
			return
		}
		handler(w, r)
	}
}

func (s *Server) serverAdminSettings(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		identity, ok := auth.IdentityFromContext(r.Context())
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if identity.Role != "admin" {
			http.Error(w, "administrator access required", http.StatusForbidden)
			return
		}
		handler(w, r)
	}
}

func (s *Server) registerSettingRoutes() {
	s.mux.Handle("GET /api/ui/config", s.auth(s.personalSettings(s.settings.HandleGetConfig)))
	s.mux.Handle("POST /api/ui/config/values", s.auth(s.personalSettings(s.refreshTenantJobsAfter(s.settings.HandleSaveConfigValues))))
	s.mux.Handle("POST /api/ui/config/reset", s.auth(s.personalSettings(s.refreshTenantJobsAfter(s.settings.HandleResetConfig))))
	s.mux.Handle("POST /api/ui/config/schedules", s.auth(s.personalSettings(s.refreshTenantJobsAfter(s.settings.HandleSaveSchedule))))
	s.mux.Handle("POST /api/ui/config/discovery-service", s.auth(s.personalSettings(s.refreshTenantJobsAfter(s.settings.HandleSaveDiscoveryService))))
	s.mux.Handle("POST /api/ui/config/replace-playlist", s.auth(s.personalSettings(s.refreshTenantJobsAfter(s.settings.HandleSaveReplacePlaylist))))

	if s.persistentAuth != nil {
		s.mux.Handle("GET /api/ui/admin/server-media", s.identityAuth(s.serverAdminSettings(s.settings.HandleGetServerMediaAdmin)))
		s.mux.Handle("POST /api/ui/admin/server-media", s.identityAuth(s.serverAdminSettings(s.settings.HandleSaveServerMediaAdmin)))
	}

	// Wizard steps are personal tenant setup operations.
	s.mux.Handle("POST /api/ui/wizard/step1", s.auth(s.personalSettings(s.refreshTenantJobsAfter(s.settings.HandleWizardStep1))))
	s.mux.Handle("POST /api/ui/wizard/step2", s.auth(s.personalSettings(s.refreshTenantJobsAfter(s.settings.HandleWizardStep2))))
	s.mux.Handle("POST /api/ui/wizard/step3", s.auth(s.personalSettings(s.refreshTenantJobsAfter(s.settings.HandleWizardStep3))))
	s.mux.Handle("POST /api/ui/wizard/youtube-music-auth", s.auth(s.personalSettings(s.settings.HandleSaveYouTubeMusicAuth)))

	// Public
	if s.cfg.ControlDBDSN == "" { s.mux.HandleFunc("GET /api/ui/setup-status", s.settings.HandleSetupStatus) }

}

func (s *Server) registerPlaylistRoutes() {
	s.mux.Handle("GET /api/ui/playlists", s.auth(s.playlistHandler(func(p *playlist.Playlist) http.HandlerFunc { return p.HandleGetPlaylist })))
	s.mux.Handle("POST /api/ui/playlists/save", s.auth(s.playlistHandler(func(p *playlist.Playlist) http.HandlerFunc { return s.handleSaveJam(p) })))
	s.mux.Handle("POST /api/ui/playlists/prefetch", s.auth(s.playlistHandler(func(p *playlist.Playlist) http.HandlerFunc { return p.HandlePrefetchCovers })))

	// custom playlists: GET list, POST import (same path); per-ID actions under prefix
	s.mux.Handle("GET /api/ui/custom-playlists", s.auth(s.playlistHandler(func(p *playlist.Playlist) http.HandlerFunc { return p.HandleGetCustomPlaylists })))
	s.mux.Handle("POST /api/ui/custom-playlists", s.auth(s.refreshTenantJobsAfter(s.playlistHandler(func(p *playlist.Playlist) http.HandlerFunc { return p.HandleImportCustomPlaylist }))))

	// ID-specific routes: DELETE /api/ui/custom-playlists/{id} and POST .../{id}/refresh
	s.mux.Handle("POST /api/ui/custom-playlists/{id}/refresh", s.auth(s.playlistHandler(func(p *playlist.Playlist) http.HandlerFunc { return p.HandleRefreshCustomPlaylist })))
	s.mux.Handle("DELETE /api/ui/custom-playlists/{id}", s.auth(s.refreshTenantJobsAfter(s.playlistHandler(func(p *playlist.Playlist) http.HandlerFunc { return p.HandleDeleteCustomPlaylist }))))

	s.mux.Handle("GET /api/ui/background-art", s.auth(s.playlistHandler(func(p *playlist.Playlist) http.HandlerFunc { return p.HandleBackgroundArt })))
}

func (s *Server) registerRunRoutes() {
	s.mux.Handle("POST /api/ui/run", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleRun })))
	s.mux.Handle("POST /api/ui/run/selected", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleRunSelected })))
	s.mux.Handle("POST /api/ui/search", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleSearchTracks })))
	s.mux.Handle("POST /api/ui/search/metadata", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleSearchMetadataPreview })))
	s.mux.Handle("POST /api/ui/search/artwork", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleSearchArtworkUpload })))
	s.mux.Handle("POST /api/ui/run/search", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleDownloadSearchedTracks })))
	s.mux.Handle("POST /api/ui/run/download-url", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleDownloadFromURL })))
	s.mux.Handle("POST /api/ui/run/download-playlist/preview", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandlePreviewYouTubePlaylist })))
	s.mux.Handle("POST /api/ui/run/download-playlist", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleDownloadYouTubePlaylist })))
	s.mux.Handle("POST /api/ui/library/replaygain", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleReplayGain })))
	s.mux.Handle("GET /api/ui/run/events", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleRunEvents })))
	s.mux.Handle("POST /api/ui/run/stop", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleStopRun })))
	s.mux.Handle("GET /api/ui/run/status", s.auth(s.runHandler(func(mr *run.ManualRun) http.HandlerFunc { return mr.HandleRunStatus })))
}

func (s *Server) registerMiscRoutes() {
	s.mux.Handle("GET /api/ui/logs", s.auth(s.handleGetLog))
	s.mux.Handle("GET /api/ui/browse", s.auth(s.handleBrowse))

	if s.persistentAuth == nil {
		coversDir := filepath.Join(s.cfg.WebDataDir, "cache", "covers")
		s.mux.Handle("GET /api/covers/", http.StripPrefix("/api/covers/", http.FileServer(http.Dir(coversDir))))
	} else {
		s.mux.Handle("GET /api/covers/{name}", s.auth(s.handleTenantCover))
	}
}

// refreshTenantJobsAfter rebuilds only the authenticated user's scheduled jobs
// after a settings or custom-playlist mutation.
func (s *Server) refreshTenantJobsAfter(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		handler(w, r)
		if s.persistentAuth == nil {
			return
		}
		env, err := tenant.FromContext(r.Context())
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := s.refreshTenantJobsForUser(ctx, env.UserID); err != nil {
			slog.Warn("tenant scheduled jobs could not be refreshed after settings change", "user_id", env.UserID, "err", err)
		}
	}
}

// small helper func for auth routing
func (s *Server) auth(h http.HandlerFunc) http.Handler {
	if s.persistentAuth != nil {
		return s.persistentAuth.RequireReadyTenant(h)
	}
	return s.authStore.RequireAuth(h)
}

func (s *Server) identityAuth(h http.HandlerFunc) http.Handler {
	if s.persistentAuth != nil {
		return s.persistentAuth.RequireIdentity(h)
	}
	return s.authStore.RequireAuth(h)
}
