package app

import (
	"net/http"

	"github.com/ramilS/polundra/internal/api"
	"github.com/ramilS/polundra/internal/ingest"
)

// sentryCLIRoutes covers the Sentry chunk-upload and artifact-bundle protocol
// that sentry-cli and the @sentry/* bundler plugins speak. Every route is
// gatePublic: they authenticate on a project artifact bearer token, never on a
// session. The {org} segment is matched and discarded — Polundra has no
// organizations.
//
// These patterns must out-rank the "/api/" fallback in apiFallbackRoutes,
// which is a session-gated 501. They do, by ServeMux specificity, and
// TestSentryCLIRoutesOutrankTheAPIFallback pins it: if that ever inverts, the
// whole surface returns 501 (or, for an unsafe method with no Origin header,
// 403 from RequireSession's origin check — either way, not the sentry-cli
// handler's own response) with nothing else failing.
//
// It registers nothing when no artifact service or chunk store is wired, so
// narrow tests can assemble a minimal app (mirrors the ArtifactService guard
// on artifactRoutes).
func sentryCLIRoutes(dependencies Dependencies) []route {
	if dependencies.ArtifactService == nil || dependencies.UploadChunks == nil ||
		dependencies.ProjectService == nil || dependencies.SourceMaps == nil ||
		dependencies.Releases == nil {
		return nil
	}
	handler := api.NewSentryCLIHandlerWithNative(
		dependencies.ArtifactService, dependencies.ProjectService, dependencies.UploadChunks,
		dependencies.SourceMaps, dependencies.Releases, dependencies.ProguardMappings, dependencies.NativeDebugFiles,
		api.Options{ReportError: dependencies.ReportError},
	)
	routes := []route{
		{pattern: "GET /api/0/organizations/{org}/chunk-upload/", gate: gatePublic, handler: http.HandlerFunc(handler.ChunkUploadOptions)},
		{pattern: "POST /api/0/organizations/{org}/chunk-upload/", gate: gatePublic, handler: http.HandlerFunc(handler.UploadChunks)},
		{pattern: "POST /api/0/organizations/{org}/artifactbundle/assemble/", gate: gatePublic, handler: http.HandlerFunc(handler.AssembleBundle)},
		{pattern: "POST /api/0/organizations/{org}/releases/", gate: gatePublic, handler: http.HandlerFunc(handler.CreateRelease)},
		{pattern: "PUT /api/0/organizations/{org}/releases/{version}/", gate: gatePublic, handler: http.HandlerFunc(handler.UpdateRelease)},
		// The org-scoped pair above is NOT what the bundler plugin calls.
		// sentry-cli picks the path from whether it has a project: `releases
		// new` requires one and always POSTs the project-scoped path, and
		// `releases finalize` PUTs the project-scoped path when -p is set
		// (which the plugin always sets) and the org-scoped one otherwise.
		// Registering only the org-scoped pair 404s every default-configured
		// plugin build, so both shapes are registered. {project} is discarded
		// like {org} — the token decides.
		{pattern: "POST /api/0/projects/{org}/{project}/releases/", gate: gatePublic, handler: http.HandlerFunc(handler.CreateRelease)},
		{pattern: "PUT /api/0/projects/{org}/{project}/releases/{version}/", gate: gatePublic, handler: http.HandlerFunc(handler.UpdateRelease)},
		// `set-commits --auto` reads these two before it touches git. They are
		// not optional decoration: a 404 here is what the plugin's swallowed
		// error message is made of, and returning an object instead of an array
		// from /repos/ makes the CLI silently skip the rest of set-commits.
		// /repos/ MUST return a JSON array.
		{pattern: "GET /api/0/organizations/{org}/repos/", gate: gatePublic, handler: http.HandlerFunc(handler.ListRepos)},
		{pattern: "GET /api/0/organizations/{org}/releases/{version}/previous-with-commits/", gate: gatePublic, handler: http.HandlerFunc(handler.PreviousReleaseWithCommits)},
		// sentry-cli 2.28.0, the one io.sentry.jvm.gradle 4.3.0 bundles, POSTs
		// here after `upload-proguard` (2.58.6 no longer does), and the plugin
		// does not pass --no-reprocessing. The CLI reads 404 as "server does
		// not support reprocessing" and any other non-2xx as a failed upload;
		// the /api/ fallback would answer 403.
		{pattern: "POST /api/0/projects/{org}/{project}/reprocessing/", gate: gatePublic, handler: http.HandlerFunc(reprocessingUnsupported)},
	}
	if dependencies.ProguardMappings == nil && dependencies.NativeDebugFiles == nil {
		return routes
	}
	// Current `debug-files upload` and `upload-proguard` both use the chunked
	// difs/assemble route. Legacy sentry-cli 2.x ProGuard upload instead posts
	// multipart data to files/dsyms; register that compatibility route only
	// when the ProGuard repository exists. {org} is discarded like everywhere
	// else here; {project} is checked against the token's project.
	routes = append(routes, route{pattern: "POST /api/0/projects/{org}/{project}/files/difs/assemble/", gate: gatePublic, handler: http.HandlerFunc(handler.AssembleDebugFiles)})
	if dependencies.ProguardMappings != nil {
		routes = append(routes, route{pattern: "POST /api/0/projects/{org}/{project}/files/dsyms/", gate: gatePublic, handler: http.HandlerFunc(handler.UploadLegacyDebugFile)})
	}
	return routes
}

// authRoutes covers session bootstrap: login, logout and the "who am I" probe.
func authRoutes(authHandler *api.AuthHandler) []route {
	return []route{
		{pattern: "POST /api/v1/auth/login", gate: gatePublic, handler: http.HandlerFunc(authHandler.Login)},
		{pattern: "POST /api/v1/auth/login/mfa", gate: gatePublic, handler: http.HandlerFunc(authHandler.LoginMFA)},
		{pattern: "POST /api/v1/auth/logout", gate: gatePublic, handler: http.HandlerFunc(authHandler.Logout)},
		{pattern: "GET /api/v1/auth/me", gate: gateSession, handler: http.HandlerFunc(authHandler.Me)},
	}
}

// ssoRoutes covers the OIDC sign-in flow. Every flow route is gatePublic:
// the whole point of the flow is that the caller has no session yet, and
// /auth/providers is read by the login page before anyone has signed in. The
// flow's own protection is the state cookie, the ID-token nonce and PKCE, not
// session middleware. With no provider configured, start answers 404 instead
// of redirecting to a provider that is not there. The provider management
// routes are the owner's alone.
func ssoRoutes(dependencies Dependencies) []route {
	routes := []route{{
		pattern: "GET /api/v1/auth/providers",
		gate:    gatePublic,
		handler: api.NewProvidersHandler(dependencies.SSOProviders, dependencies.MembersUseSSOOnly, dependencies.OAuthService != nil, api.Options{ReportError: dependencies.ReportError}),
	}}
	if dependencies.SSOHandler != nil {
		routes = append(routes,
			route{pattern: "GET /api/v1/auth/sso/start", gate: gatePublic, handler: http.HandlerFunc(dependencies.SSOHandler.Start)},
			route{pattern: "GET /api/v1/auth/sso/callback", gate: gatePublic, handler: http.HandlerFunc(dependencies.SSOHandler.Callback)},
		)
	}
	if dependencies.SSOProviderAdministration != nil {
		handler := api.NewSSOProviderHandler(dependencies.SSOProviderAdministration, api.Options{ReportError: dependencies.ReportError})
		routes = append(routes,
			route{pattern: "GET /api/v1/settings/sso-providers", gate: gateOwner, handler: http.HandlerFunc(handler.List)},
			route{pattern: "POST /api/v1/settings/sso-providers", gate: gateOwner, handler: http.HandlerFunc(handler.Create)},
			route{pattern: "PUT /api/v1/settings/sso-providers/{slug}", gate: gateOwner, handler: http.HandlerFunc(handler.Update)},
			route{pattern: "DELETE /api/v1/settings/sso-providers/{slug}", gate: gateOwner, handler: http.HandlerFunc(handler.Delete)},
		)
	}
	return routes
}

// userRoutes covers self-service and owner-administered user management.
func userRoutes(dependencies Dependencies) []route {
	// The same LoginLimiter instance as authHandler's: ChangeOwnPassword
	// verifies a password (the one thing on this handler that needs
	// throttling), keyed per user id rather than per email+IP — see
	// api.NewUserHandler's doc comment.
	userHandler := api.NewUserHandler(dependencies.UserAdminService, dependencies.LoginLimiter, api.Options{ReportError: dependencies.ReportError})
	sessionHandler := api.NewSessionHandler(dependencies.AccountSessionService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		// Self-service password change: any signed-in user, acting on themselves.
		// Deliberately not under RequireOwner — see UserHandler.ChangeOwnPassword.
		{pattern: "POST /api/v1/auth/password", gate: gateSession, handler: http.HandlerFunc(userHandler.ChangeOwnPassword)},
		{pattern: "PATCH /api/v1/auth/me", gate: gateSession, handler: http.HandlerFunc(userHandler.RenameSelf)},
		{pattern: "GET /api/v1/auth/sessions", gate: gateSession, handler: http.HandlerFunc(sessionHandler.List)},
		{pattern: "DELETE /api/v1/auth/sessions/{id}", gate: gateSession, handler: http.HandlerFunc(sessionHandler.Revoke)},
		{pattern: "POST /api/v1/auth/sessions/revoke-others", gate: gateSession, handler: http.HandlerFunc(sessionHandler.RevokeOthers)},
		{pattern: "GET /api/v1/users", gate: gateOwner, handler: http.HandlerFunc(userHandler.ListUsers)},
		{pattern: "POST /api/v1/users", gate: gateOwner, handler: http.HandlerFunc(userHandler.CreateUser)},
		{pattern: "PATCH /api/v1/users/{id}", gate: gateOwner, handler: http.HandlerFunc(userHandler.PatchUser)},
		{pattern: "POST /api/v1/users/{id}/password", gate: gateOwner, handler: http.HandlerFunc(userHandler.SetPassword)},
		{pattern: "GET /api/v1/users/assignable", gate: gateMember, handler: http.HandlerFunc(userHandler.ListAssignable)},
	}
}

func inviteRoutes(dependencies Dependencies) []route {
	if dependencies.InviteAdminService == nil || dependencies.InviteAcceptService == nil {
		return nil
	}
	handler := api.NewInviteHandler(dependencies.InviteAdminService, dependencies.InviteAcceptService, dependencies.LoginLimiter, api.Options{
		CookieSecure: dependencies.CookieSecure,
		ReportError:  dependencies.ReportError,
	})
	return []route{
		{pattern: "GET /api/v1/users/invites", gate: gateOwner, handler: http.HandlerFunc(handler.List)},
		{pattern: "POST /api/v1/users/invites", gate: gateOwner, handler: http.HandlerFunc(handler.Create)},
		{pattern: "POST /api/v1/users/invites/{id}/revoke", gate: gateOwner, handler: http.HandlerFunc(handler.Revoke)},
		{pattern: "POST /api/v1/auth/invite", gate: gatePublic, handler: http.HandlerFunc(handler.Lookup)},
		{pattern: "POST /api/v1/auth/invite/accept", gate: gatePublic, handler: http.HandlerFunc(handler.Accept)},
	}
}

func mfaRoutes(dependencies Dependencies) []route {
	if dependencies.MFAService == nil {
		return nil
	}
	handler := api.NewMFAHandler(dependencies.MFAService, dependencies.LoginLimiter, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/auth/mfa", gate: gateSession, handler: http.HandlerFunc(handler.Status)},
		{pattern: "POST /api/v1/auth/mfa/setup", gate: gateSession, handler: http.HandlerFunc(handler.BeginEnrollment)},
		{pattern: "POST /api/v1/auth/mfa/enable", gate: gateSession, handler: http.HandlerFunc(handler.ConfirmEnrollment)},
		{pattern: "POST /api/v1/auth/mfa/recovery-codes", gate: gateSession, handler: http.HandlerFunc(handler.RegenerateRecoveryCodes)},
		{pattern: "POST /api/v1/auth/mfa/disable", gate: gateSession, handler: http.HandlerFunc(handler.Disable)},
		{pattern: "DELETE /api/v1/users/{id}/mfa", gate: gateOwner, handler: http.HandlerFunc(handler.Reset)},
	}
}

func apiTokenRoutes(dependencies Dependencies) []route {
	if dependencies.APITokenService == nil {
		return nil
	}
	handler := api.NewAPITokenHandler(dependencies.APITokenService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/auth/tokens", gate: gateSession, handler: http.HandlerFunc(handler.List)},
		{pattern: "POST /api/v1/auth/tokens", gate: gateSession, handler: http.HandlerFunc(handler.Create)},
		{pattern: "POST /api/v1/auth/tokens/{id}/revoke", gate: gateSession, handler: http.HandlerFunc(handler.Revoke)},
	}
}

func agentRoutes(dependencies Dependencies) []route {
	if dependencies.AgentService == nil {
		return nil
	}
	handler := api.NewAgentHandler(dependencies.AgentService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/agents", gate: gateOwner, handler: http.HandlerFunc(handler.List)},
		{pattern: "POST /api/v1/agents", gate: gateOwner, handler: http.HandlerFunc(handler.Create)},
		{pattern: "POST /api/v1/agents/{id}/tokens", gate: gateOwner, handler: http.HandlerFunc(handler.CreateToken)},
		{pattern: "POST /api/v1/agents/{id}/tokens/{token_id}/revoke", gate: gateOwner, handler: http.HandlerFunc(handler.RevokeToken)},
	}
}

// mcpRoutes mounts the MCP endpoint. It is gatePublic because it
// authenticates on a personal API token, never on a session; every method is
// routed to it so the transport answers GET and DELETE itself instead of the
// dashboard serving HTML.
func mcpRoutes(dependencies Dependencies) []route {
	if dependencies.APITokenService == nil {
		return nil
	}
	var oauthTokens api.MCPOAuth
	if dependencies.OAuthService != nil {
		oauthTokens = dependencies.OAuthService
	}
	handler := api.NewMCPHandler(api.MCPDependencies{
		Tokens:   dependencies.APITokenService,
		OAuth:    oauthTokens,
		Scopes:   dependencies.ScopeResolver,
		Issues:   dependencies.IssueService,
		Projects: dependencies.ProjectService,
		Users:    dependencies.UserAdminService,
		Feedback: dependencies.Feedback,

		InboundFilters:      dependencies.InboundFilterService,
		SpikeProtection:     dependencies.SpikeProtectionService,
		GroupingRules:       dependencies.GroupingRuleService,
		DataScrubbing:       dependencies.DataScrubbingService,
		GlobalDataScrubbing: dependencies.GlobalDataScrubbingService,
		Notifications:       dependencies.NotificationService,
		Trackers:            dependencies.TrackerService,
		PublicURL:           dependencies.PublicURL,
	}, api.Options{ReportError: dependencies.ReportError, Audit: dependencies.Audit})
	return []route{
		{pattern: "/mcp", gate: gatePublic, handler: handler},
	}
}

func oauthRoutes(dependencies Dependencies) []route {
	if dependencies.OAuthService == nil {
		off := http.HandlerFunc(api.OAuthNotEnabled)
		return []route{
			{pattern: api.ProtectedResourceMetadataPath, gate: gatePublic, handler: off},
			{pattern: api.AuthorizationServerMetadataPath, gate: gatePublic, handler: off},
			{pattern: api.OAuthTokenPath, gate: gatePublic, handler: off},
			{pattern: api.OAuthRegisterPath, gate: gatePublic, handler: off},
			{pattern: "/api/v1/oauth/", gate: gatePublic, handler: off},
		}
	}
	handler := api.NewOAuthHandler(dependencies.OAuthService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: api.ProtectedResourceMetadataPath, gate: gatePublic, handler: handler.ProtectedResourceMetadata()},
		{pattern: api.AuthorizationServerMetadataPath, gate: gatePublic, handler: http.HandlerFunc(handler.AuthorizationServerMetadata)},
		{pattern: api.OAuthTokenPath, gate: gatePublic, handler: http.HandlerFunc(handler.Token)},
		{pattern: api.OAuthRegisterPath, gate: gatePublic, handler: http.HandlerFunc(handler.Register)},
		{pattern: "POST /api/v1/oauth/requests", gate: gatePublic, handler: http.HandlerFunc(handler.StartRequest)},
		{pattern: "GET /api/v1/oauth/requests/{rid}", gate: gateSession, handler: http.HandlerFunc(handler.DescribeRequest)},
		{pattern: "POST /api/v1/oauth/requests/{rid}/decision", gate: gateSession, handler: http.HandlerFunc(handler.Decide)},
		{pattern: "GET /api/v1/oauth/grants", gate: gateSession, handler: http.HandlerFunc(handler.ListGrants)},
		{pattern: "POST /api/v1/oauth/grants/{id}/revoke", gate: gateSession, handler: http.HandlerFunc(handler.RevokeGrant)},
	}
}

// projectRoutes covers project and ingest-key management.
func projectRoutes(dependencies Dependencies) []route {
	projectHandler := api.NewProjectHandler(dependencies.ProjectService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/projects", gate: gateMember, handler: http.HandlerFunc(projectHandler.ListProjects)},
		{pattern: "POST /api/v1/projects", gate: gateOwner, handler: http.HandlerFunc(projectHandler.CreateProject)},
		{pattern: "PATCH /api/v1/projects/{slug}", gate: gateOwner, handler: http.HandlerFunc(projectHandler.UpdateProject)},
		{pattern: "PUT /api/v1/projects/{slug}/source-links", gate: gateOwner, handler: http.HandlerFunc(projectHandler.UpdateSourceLinks)},
		{pattern: "PUT /api/v1/projects/{slug}/allowed-domains", gate: gateOwner, handler: http.HandlerFunc(projectHandler.UpdateAllowedDomains)},
		{pattern: "PUT /api/v1/projects/{slug}/rate-limit", gate: gateOwner, handler: http.HandlerFunc(projectHandler.UpdateEventRateLimit)},
		{pattern: "GET /api/v1/projects/{slug}/keys", gate: gateMember, handler: http.HandlerFunc(projectHandler.ListKeys)},
		{pattern: "POST /api/v1/projects/{slug}/keys", gate: gateOwner, handler: http.HandlerFunc(projectHandler.CreateKey)},
		{pattern: "POST /api/v1/projects/{slug}/keys/{id}/revoke", gate: gateOwner, handler: http.HandlerFunc(projectHandler.RevokeKey)},
	}
}

// artifactRoutes covers the artifact inventory, artifact-token
// management, and source-map upload. Each surface registers only when its own
// dependencies are wired, so narrow tests can still assemble a minimal app.
func artifactRoutes(dependencies Dependencies) []route {
	var routes []route
	if dependencies.ArtifactCatalog != nil && dependencies.ProjectService != nil {
		catalog := api.NewArtifactCatalogHandler(dependencies.ArtifactCatalog, dependencies.ProjectService, dependencies.ForgetDebugFile, api.Options{ReportError: dependencies.ReportError})
		routes = append(routes,
			route{pattern: "GET /api/v1/projects/{slug}/artifacts", gate: gateMember, handler: http.HandlerFunc(catalog.List)},
			route{pattern: "DELETE /api/v1/projects/{slug}/artifacts/{type}/{id}", gate: gateOwner, handler: http.HandlerFunc(catalog.Delete)},
		)
	}
	if dependencies.ArtifactService == nil {
		return routes
	}
	artifactHandler := api.NewArtifactHandler(dependencies.ArtifactService, dependencies.ProjectService, dependencies.SourceMaps, api.Options{ReportError: dependencies.ReportError})
	return append(routes,
		route{pattern: "GET /api/v1/projects/{slug}/artifact-tokens", gate: gateMember, handler: http.HandlerFunc(artifactHandler.ListTokens)},
		route{pattern: "POST /api/v1/projects/{slug}/artifact-tokens", gate: gateOwner, handler: http.HandlerFunc(artifactHandler.CreateToken)},
		route{pattern: "POST /api/v1/projects/{slug}/artifact-tokens/{id}/revoke", gate: gateOwner, handler: http.HandlerFunc(artifactHandler.RevokeToken)},
		route{pattern: "POST /api/v1/projects/{slug}/sourcemaps", gate: gatePublic, handler: http.HandlerFunc(artifactHandler.UploadSourceMap)},
	)
}

// groupingRuleRoutes covers grouping-rule management. It registers nothing
// when no grouping-rule service is wired (mirrors the ArtifactService guard),
// so narrow tests can assemble a minimal app.
func groupingRuleRoutes(dependencies Dependencies) []route {
	if dependencies.GroupingRuleService == nil {
		return nil
	}
	groupingRuleHandler := api.NewGroupingRuleHandler(dependencies.GroupingRuleService, dependencies.ProjectService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/projects/{slug}/grouping-rules", gate: gateMember, handler: http.HandlerFunc(groupingRuleHandler.ListRules)},
		{pattern: "POST /api/v1/projects/{slug}/grouping-rules", gate: gateOwner, handler: http.HandlerFunc(groupingRuleHandler.CreateRule)},
		{pattern: "PATCH /api/v1/projects/{slug}/grouping-rules/{id}", gate: gateOwner, handler: http.HandlerFunc(groupingRuleHandler.UpdateRule)},
		{pattern: "POST /api/v1/projects/{slug}/grouping-rules/{id}/move", gate: gateOwner, handler: http.HandlerFunc(groupingRuleHandler.MoveRule)},
		{pattern: "DELETE /api/v1/projects/{slug}/grouping-rules/{id}", gate: gateOwner, handler: http.HandlerFunc(groupingRuleHandler.DeleteRule)},
	}
}

// dataScrubbingRoutes covers a project's scrubbing configuration. Like
// groupingRuleRoutes it registers nothing when no service is wired.
func dataScrubbingRoutes(dependencies Dependencies) []route {
	if dependencies.DataScrubbingService == nil {
		return nil
	}
	handler := api.NewDataScrubbingHandler(dependencies.DataScrubbingService, dependencies.ProjectService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/projects/{slug}/data-scrubbing", gate: gateMember, handler: http.HandlerFunc(handler.Get)},
		{pattern: "PUT /api/v1/projects/{slug}/data-scrubbing", gate: gateOwner, handler: http.HandlerFunc(handler.Update)},
		{pattern: "POST /api/v1/projects/{slug}/data-scrubbing/preview", gate: gateOwner, handler: http.HandlerFunc(handler.Preview)},
	}
}

func inboundFilterRoutes(dependencies Dependencies) []route {
	if dependencies.InboundFilterService == nil {
		return nil
	}
	handler := api.NewInboundFilterHandler(dependencies.InboundFilterService, dependencies.ProjectService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/projects/{slug}/inbound-filters", gate: gateOwner, handler: http.HandlerFunc(handler.Get)},
		{pattern: "PUT /api/v1/projects/{slug}/inbound-filters", gate: gateOwner, handler: http.HandlerFunc(handler.Update)},
	}
}

func spikeProtectionRoutes(dependencies Dependencies) []route {
	if dependencies.SpikeProtectionService == nil {
		return nil
	}
	handler := api.NewSpikeProtectionHandler(dependencies.SpikeProtectionService, dependencies.ProjectService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/projects/{slug}/spike-protection", gate: gateOwner, handler: http.HandlerFunc(handler.Get)},
		{pattern: "PUT /api/v1/projects/{slug}/spike-protection", gate: gateOwner, handler: http.HandlerFunc(handler.Update)},
	}
}

// savedFilterRoutes covers the issue list's saved filters. The project routes
// are gateMember: a filter shared to a project is readable by its readers. The
// every-project list's filters and the delete act only on the caller's own.
func savedFilterRoutes(dependencies Dependencies) []route {
	if dependencies.SavedFilterService == nil {
		return nil
	}
	handler := api.NewSavedFilterHandler(dependencies.SavedFilterService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/projects/{slug}/saved-filters", gate: gateMember, handler: http.HandlerFunc(handler.List)},
		{pattern: "POST /api/v1/projects/{slug}/saved-filters", gate: gateMember, handler: http.HandlerFunc(handler.Create)},
		{pattern: "GET /api/v1/saved-filters", gate: gateSession, handler: http.HandlerFunc(handler.List)},
		{pattern: "POST /api/v1/saved-filters", gate: gateSession, handler: http.HandlerFunc(handler.Create)},
		{pattern: "DELETE /api/v1/saved-filters/{id}", gate: gateSession, handler: http.HandlerFunc(handler.Delete)},
	}
}

// notificationRoutes covers the projects' and the instance's notification channels. Every route
// is owner-only, reads included: a webhook URL can itself be a credential.
// It registers nothing when no service is wired.
func notificationRoutes(dependencies Dependencies) []route {
	if dependencies.NotificationService == nil {
		return nil
	}
	handler := api.NewNotificationHandler(dependencies.NotificationService, dependencies.ProjectService, api.Options{ReportError: dependencies.ReportError})
	instance := api.NewInstanceNotificationHandler(dependencies.NotificationService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/projects/{slug}/notification-channels", gate: gateOwner, handler: http.HandlerFunc(handler.List)},
		{pattern: "POST /api/v1/projects/{slug}/notification-channels", gate: gateOwner, handler: http.HandlerFunc(handler.Create)},
		{pattern: "PUT /api/v1/projects/{slug}/notification-channels/{id}", gate: gateOwner, handler: http.HandlerFunc(handler.Update)},
		{pattern: "DELETE /api/v1/projects/{slug}/notification-channels/{id}", gate: gateOwner, handler: http.HandlerFunc(handler.Delete)},
		{pattern: "POST /api/v1/projects/{slug}/notification-channels/{id}/test", gate: gateOwner, handler: http.HandlerFunc(handler.SendTest)},
		{pattern: "GET /api/v1/projects/{slug}/notification-channels/{id}/deliveries", gate: gateOwner, handler: http.HandlerFunc(handler.Attempts)},
		{pattern: "GET /api/v1/projects/{slug}/notification-mute-rules", gate: gateOwner, handler: http.HandlerFunc(handler.ProjectMuteRules)},
		{pattern: "PUT /api/v1/projects/{slug}/notification-mute-rules", gate: gateOwner, handler: http.HandlerFunc(handler.SetProjectMuteRules)},
		{pattern: "GET /api/v1/notification-channels", gate: gateOwner, handler: http.HandlerFunc(instance.List)},
		{pattern: "POST /api/v1/notification-channels", gate: gateOwner, handler: http.HandlerFunc(instance.Create)},
		{pattern: "PUT /api/v1/notification-channels/{id}", gate: gateOwner, handler: http.HandlerFunc(instance.Update)},
		{pattern: "DELETE /api/v1/notification-channels/{id}", gate: gateOwner, handler: http.HandlerFunc(instance.Delete)},
		{pattern: "POST /api/v1/notification-channels/{id}/test", gate: gateOwner, handler: http.HandlerFunc(instance.SendTest)},
		{pattern: "GET /api/v1/notification-channels/{id}/deliveries", gate: gateOwner, handler: http.HandlerFunc(instance.Attempts)},
	}
}

// trackerRoutes covers tracker integrations and the tasks of issues. A token is
// a credential, so configuring an integration is the owner's alone, while any
// member who can read an issue may create its task.
func trackerRoutes(dependencies Dependencies) []route {
	if dependencies.TrackerService == nil {
		return nil
	}
	options := api.Options{ReportError: dependencies.ReportError}
	handler := api.NewTrackerIntegrationHandler(dependencies.TrackerService, dependencies.ProjectService, options)
	instance := api.NewInstanceTrackerIntegrationHandler(dependencies.TrackerService, options)
	links := api.NewTrackerLinkHandler(dependencies.TrackerService, dependencies.IssueService, options)
	return []route{
		{pattern: "GET /api/v1/projects/{slug}/tracker-integrations", gate: gateOwner, handler: http.HandlerFunc(handler.List)},
		{pattern: "POST /api/v1/projects/{slug}/tracker-integrations", gate: gateOwner, handler: http.HandlerFunc(handler.Create)},
		{pattern: "PUT /api/v1/projects/{slug}/tracker-integrations/{id}", gate: gateOwner, handler: http.HandlerFunc(handler.Update)},
		{pattern: "DELETE /api/v1/projects/{slug}/tracker-integrations/{id}", gate: gateOwner, handler: http.HandlerFunc(handler.Delete)},
		{pattern: "POST /api/v1/projects/{slug}/tracker-integrations/{id}/preview", gate: gateOwner, handler: http.HandlerFunc(handler.Preview)},
		{pattern: "GET /api/v1/tracker-integrations", gate: gateOwner, handler: http.HandlerFunc(instance.List)},
		{pattern: "POST /api/v1/tracker-integrations", gate: gateOwner, handler: http.HandlerFunc(instance.Create)},
		{pattern: "PUT /api/v1/tracker-integrations/{id}", gate: gateOwner, handler: http.HandlerFunc(instance.Update)},
		{pattern: "DELETE /api/v1/tracker-integrations/{id}", gate: gateOwner, handler: http.HandlerFunc(instance.Delete)},
		{pattern: "POST /api/v1/tracker-integrations/{id}/preview", gate: gateOwner, handler: http.HandlerFunc(instance.Preview)},
		{pattern: "GET /api/v1/issues/{id}/tracker-links", gate: gateMember, handler: http.HandlerFunc(links.List)},
		{pattern: "POST /api/v1/issues/{id}/tracker-links", gate: gateMember, handler: http.HandlerFunc(links.Create)},
		{pattern: "POST /api/v1/issues/{id}/tracker-links/attach", gate: gateMember, handler: http.HandlerFunc(links.Attach)},
		{pattern: "DELETE /api/v1/issues/{id}/tracker-links/{link_id}", gate: gateMember, handler: http.HandlerFunc(links.Delete)},
	}
}

// telegramRoutes covers the caller's own Telegram link. Every route is
// gateSession: it acts on the signed-in user, and the projects it accepts are
// checked against the caller's scope in the handler.
func telegramRoutes(dependencies Dependencies) []route {
	if dependencies.TelegramLinkService == nil || dependencies.ProjectService == nil {
		return nil
	}
	handler := api.NewTelegramHandler(dependencies.TelegramLinkService, dependencies.ProjectService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/auth/telegram", gate: gateSession, handler: http.HandlerFunc(handler.Status)},
		{pattern: "DELETE /api/v1/auth/telegram", gate: gateSession, handler: http.HandlerFunc(handler.Unlink)},
		{pattern: "POST /api/v1/auth/telegram/code", gate: gateSession, handler: http.HandlerFunc(handler.IssueCode)},
		{pattern: "PUT /api/v1/auth/telegram/preferences", gate: gateSession, handler: http.HandlerFunc(handler.SetPreferences)},
	}
}

// globalDataScrubbingRoutes covers the instance-wide scrubbing rules, which
// only an owner may read or change. It registers nothing when no service is
// wired, independently of the per-project routes.
func globalDataScrubbingRoutes(dependencies Dependencies) []route {
	if dependencies.GlobalDataScrubbingService == nil {
		return nil
	}
	handler := api.NewGlobalDataScrubbingHandler(dependencies.GlobalDataScrubbingService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/settings/data-scrubbing", gate: gateOwner, handler: http.HandlerFunc(handler.Get)},
		{pattern: "PUT /api/v1/settings/data-scrubbing", gate: gateOwner, handler: http.HandlerFunc(handler.Update)},
		{pattern: "POST /api/v1/settings/data-scrubbing/preview", gate: gateOwner, handler: http.HandlerFunc(handler.Preview)},
	}
}

// issueRoutes covers issue and event reads, issue mutation, and the tag and
// user facets derived from the same issue service.
func issueRoutes(dependencies Dependencies) []route {
	issueHandler := api.NewIssueHandler(dependencies.IssueService, api.Options{ReportError: dependencies.ReportError})
	facetHandler := api.NewFacetHandler(dependencies.IssueService, api.Options{ReportError: dependencies.ReportError})
	usersFacetHandler := api.NewUsersFacetHandler(dependencies.IssueService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/projects/{slug}/issues", gate: gateMember, handler: http.HandlerFunc(issueHandler.ListIssues)},
		{pattern: "GET /api/v1/issues", gate: gateMember, handler: http.HandlerFunc(issueHandler.ListIssues)},
		{pattern: "GET /api/v1/issues/counts", gate: gateMember, handler: http.HandlerFunc(issueHandler.IssueCounts)},
		{pattern: "GET /api/v1/issues/{id}", gate: gateMember, handler: http.HandlerFunc(issueHandler.IssueDetail)},
		{pattern: "PATCH /api/v1/issues/{id}", gate: gateMember, handler: http.HandlerFunc(issueHandler.PatchIssue)},
		{pattern: "GET /api/v1/issues/{id}/changes", gate: gateMember, handler: http.HandlerFunc(issueHandler.IssueChanges)},
		{pattern: "POST /api/v1/issues/{id}/merge", gate: gateMember, handler: http.HandlerFunc(issueHandler.MergeIssue)},
		{pattern: "DELETE /api/v1/issues/{id}", gate: gateOwner, handler: http.HandlerFunc(issueHandler.DeleteIssue)},
		{pattern: "DELETE /api/v1/issues", gate: gateOwner, handler: http.HandlerFunc(issueHandler.DeleteIssues)},
		{pattern: "DELETE /api/v1/projects/{slug}/issues", gate: gateOwner, handler: http.HandlerFunc(issueHandler.DeleteMatchingIssues)},
		{pattern: "POST /api/v1/issues/{id}/view", gate: gateMember, handler: http.HandlerFunc(issueHandler.RecordView)},
		{pattern: "GET /api/v1/issues/{id}/events/latest", gate: gateMember, handler: http.HandlerFunc(issueHandler.LatestEvent)},
		{pattern: "GET /api/v1/issues/{id}/events", gate: gateMember, handler: http.HandlerFunc(issueHandler.IssueEvents)},
		{pattern: "GET /api/v1/issues/{id}/stats", gate: gateMember, handler: http.HandlerFunc(issueHandler.IssueStats)},
		{pattern: "GET /api/v1/issues/{id}/digest", gate: gateMember, handler: http.HandlerFunc(issueHandler.IssueDigest)},
		{pattern: "GET /api/v1/events/{event_id}", gate: gateMember, handler: http.HandlerFunc(issueHandler.EventByID)},
		{pattern: "GET /api/v1/events/{event_id}/timeline", gate: gateMember, handler: http.HandlerFunc(issueHandler.Timeline)},
		{pattern: "GET /api/v1/projects/{slug}/tags", gate: gateMember, handler: http.HandlerFunc(facetHandler.TagKeys)},
		{pattern: "GET /api/v1/projects/{slug}/tags/{key}/values", gate: gateMember, handler: http.HandlerFunc(facetHandler.TagValues)},
		{pattern: "GET /api/v1/issues/{id}/users", gate: gateMember, handler: http.HandlerFunc(usersFacetHandler.IssueUsers)},
	}
}

// feedbackRoutes covers user feedback reads. It registers nothing when no
// repository is wired.
func feedbackRoutes(dependencies Dependencies) []route {
	if dependencies.Feedback == nil || dependencies.ProjectService == nil {
		return nil
	}
	handler := api.NewFeedbackHandler(dependencies.Feedback, dependencies.ProjectService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/issues/{id}/feedback", gate: gateMember, handler: http.HandlerFunc(handler.IssueFeedback)},
		{pattern: "GET /api/v1/projects/{slug}/feedback", gate: gateMember, handler: http.HandlerFunc(handler.ProjectFeedback)},
	}
}

func digestLinkRoutes(dependencies Dependencies) []route {
	if dependencies.DigestLinkService == nil {
		return nil
	}
	handler := api.NewDigestLinkHandler(dependencies.DigestLinkService, dependencies.IssueService, dependencies.PublicURL, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "POST /api/v1/issues/{id}/digest-links", gate: gateMember, handler: http.HandlerFunc(handler.Create)},
		{pattern: "DELETE /api/v1/issues/{id}/digest-links", gate: gateMember, handler: http.HandlerFunc(handler.RevokeAll)},
		{pattern: "GET /api/v1/digest-links/{token}", gate: gatePublic, handler: http.HandlerFunc(handler.Digest)},
	}
}

// groupRoutes covers group administration. It registers nothing when no group
// service is wired (mirrors the ArtifactService guard). Every route but the
// caller's own group names is gateOwner: owners bypass groups entirely, and only an owner may create or
// edit the groups that gate everyone else.
func groupRoutes(dependencies Dependencies) []route {
	if dependencies.GroupService == nil {
		return nil
	}
	groupHandler := api.NewGroupHandler(dependencies.GroupService, api.Options{ReportError: dependencies.ReportError})
	return []route{
		{pattern: "GET /api/v1/auth/groups", gate: gateSession, handler: http.HandlerFunc(groupHandler.ListOwnGroups)},
		{pattern: "GET /api/v1/groups", gate: gateOwner, handler: http.HandlerFunc(groupHandler.ListGroups)},
		{pattern: "POST /api/v1/groups", gate: gateOwner, handler: http.HandlerFunc(groupHandler.CreateGroup)},
		{pattern: "GET /api/v1/groups/{id}", gate: gateOwner, handler: http.HandlerFunc(groupHandler.GetGroup)},
		{pattern: "PATCH /api/v1/groups/{id}", gate: gateOwner, handler: http.HandlerFunc(groupHandler.PatchGroup)},
		{pattern: "DELETE /api/v1/groups/{id}", gate: gateOwner, handler: http.HandlerFunc(groupHandler.DeleteGroup)},
		{pattern: "PUT /api/v1/groups/{id}/members", gate: gateOwner, handler: http.HandlerFunc(groupHandler.PutMembers)},
		{pattern: "PUT /api/v1/groups/{id}/projects", gate: gateOwner, handler: http.HandlerFunc(groupHandler.PutProjects)},
	}
}

// ingestRoutes covers envelope ingestion. Public ingestion authenticates on
// the Sentry key alone, so it is mounted outside RequireSession. The {$}
// anchor matters for the trailing-slash pattern: without it, ServeMux treats
// "/api/{project_id}/envelope/" as a subtree match that would swallow
// /api/{id}/envelope/anything below it. It is not what keeps the retired
// /api/v1/envelope path out — that path matches the plain no-slash pattern
// below like any other numeric-looking segment; ProjectIDFromPath rejecting
// "v1" as non-numeric is what fails it closed (see
// TestRetiredEnvelopePathFailsClosedThroughTheRealHandler). The no-slash
// variants spare clients a redirect on a POST body. The legacy store endpoint
// and the security report endpoint follow the same shape. Each registers nothing when its handler is not wired.
func ingestRoutes(dependencies Dependencies) []route {
	var routes []route
	if dependencies.EnvelopeHandler != nil {
		routes = append(routes, publicIngestRoutes("envelope", ingest.WithCORS(dependencies.EnvelopeHandler, dependencies.IngestOriginGate))...)
	}
	if dependencies.StoreHandler != nil {
		routes = append(routes, publicIngestRoutes("store", ingest.WithCORS(dependencies.StoreHandler, dependencies.IngestOriginGate))...)
	}
	if dependencies.SecurityHandler != nil {
		routes = append(routes, publicIngestRoutes("security", ingest.WithCORS(dependencies.SecurityHandler, dependencies.IngestOriginGate))...)
	}
	return routes
}

func publicIngestRoutes(endpoint string, handler http.Handler) []route {
	return []route{
		{pattern: "POST /api/{project_id}/" + endpoint + "/{$}", gate: gatePublic, handler: handler},
		{pattern: "POST /api/{project_id}/" + endpoint, gate: gatePublic, handler: handler},
		{pattern: "OPTIONS /api/{project_id}/" + endpoint + "/{$}", gate: gatePublic, handler: handler},
		{pattern: "OPTIONS /api/{project_id}/" + endpoint, gate: gatePublic, handler: handler},
	}
}

// apiFallbackRoutes keeps an unknown API path on the API contract — 501, not
// a 200 of dashboard HTML. The literal "/api/" subtree pattern cannot coexist
// with the ingest pattern (ServeMux panics on the ambiguous overlap), but a
// broader "/api/" subtree is unambiguously less specific than every wildcard
// route above and coexists fine, and keeps mux.Handler's pattern lookup
// working for guardAPIBoundary's bypass check.
func apiFallbackRoutes() []route {
	return []route{
		{pattern: "/api/", gate: gateSession, handler: http.HandlerFunc(notImplemented)},
	}
}
