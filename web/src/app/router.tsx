import { Navigate, Route, Routes } from "react-router-dom";

import { AppShell } from "@/app/AppShell";
import { NotFoundPage } from "@/app/NotFoundPage";
import { RequireOwner } from "@/app/RequireOwner";
import { RequireSession } from "@/app/RequireSession";
import { ScrollToTop } from "@/app/ScrollToTop";
import { AccountPage } from "@/features/account/AccountPage";
import { AssistantsPage } from "@/features/assistants/AssistantsPage";
import { InvitePage } from "@/features/auth/InvitePage";
import { LoginPage } from "@/features/auth/LoginPage";
import { IssueDetailPage } from "@/features/issue-detail/IssueDetailPage";
import { GroupsPage } from "@/features/groups/GroupsPage";
import { IssueEventsPage } from "@/features/issue-detail/IssueEventsPage";
import { AllIssuesPage, IssueStreamPage } from "@/features/issues/IssueStreamPage";
import { ProjectsPage } from "@/features/projects/ProjectsPage";
import { ProjectsProvider } from "@/features/projects/ProjectsProvider";
import { ArtifactTokensPage } from "@/features/settings/ArtifactTokensPage";
import { ArtifactsPage } from "@/features/artifacts/ArtifactsPage";
import { ConsentPage } from "@/features/oauth/ConsentPage";
import { DataScrubbingPage } from "@/features/settings/DataScrubbingPage";
import { GlobalDataScrubbingPage } from "@/features/settings/GlobalDataScrubbingPage";
import { SsoProvidersPage } from "@/features/settings/SsoProvidersPage";
import { InboundFiltersPage } from "@/features/settings/InboundFiltersPage";
import { GroupingRulesPage } from "@/features/settings/GroupingRulesPage";
import { KeysPage } from "@/features/settings/KeysPage";
import { InstanceNotificationsPage, NotificationsPage } from "@/features/settings/NotificationsPage";
import { ProjectGeneralPage } from "@/features/settings/ProjectGeneralPage";
import { ProjectSettingsLayout } from "@/features/settings/ProjectSettingsLayout";
import { InstanceTrackersPage, TrackersPage } from "@/features/settings/TrackersPage";
import { UsersPage } from "@/features/users/UsersPage";

/**
 * `/login`, `/oauth/authorize` and `/invite/:token` are the unguarded routes. Everything else renders inside
 * `RequireSession` and the shell.
 *
 * Filters live in the query string rather than component state, so a filtered
 * stream and an individual issue are both shareable URLs.
 */
export function AppRouter() {
  return (
    <>
      <ScrollToTop />
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/oauth/authorize" element={<ConsentPage />} />
        <Route path="/invite/:token" element={<InvitePage />} />
        <Route
          element={
            <RequireSession>
              <ProjectsProvider>
                <AppShell />
              </ProjectsProvider>
            </RequireSession>
          }
        >
          <Route path="/" element={<Navigate to="/issues" replace />} />
          <Route path="/projects" element={<ProjectsPage />} />
          <Route path="/issues" element={<AllIssuesPage />} />
          <Route path="/settings" element={<Navigate to="account" replace />} />
          <Route path="/settings/account" element={<AccountPage />} />
          <Route path="/settings/assistants" element={<AssistantsPage />} />
          <Route
            path="/settings/users"
            element={
              <RequireOwner>
                <UsersPage />
              </RequireOwner>
            }
          />
          <Route
            path="/settings/groups"
            element={
              <RequireOwner subject="groups">
                <GroupsPage />
              </RequireOwner>
            }
          />
          <Route
            path="/settings/data-scrubbing"
            element={
              <RequireOwner subject="data scrubbing">
                <GlobalDataScrubbingPage />
              </RequireOwner>
            }
          />
          <Route
            path="/settings/sso"
            element={
              <RequireOwner subject="single sign-on">
                <SsoProvidersPage />
              </RequireOwner>
            }
          />
          <Route
            path="/settings/notifications"
            element={
              <RequireOwner subject="notifications">
                <InstanceNotificationsPage />
              </RequireOwner>
            }
          />
          <Route
            path="/settings/trackers"
            element={
              <RequireOwner subject="issue trackers">
                <InstanceTrackersPage />
              </RequireOwner>
            }
          />
          {/* A project's own URL and its settings folder have no screen of their
              own; landing on them from a trimmed link should reach the nearest
              real one rather than a not-found page. */}
          <Route path="/:slug" element={<Navigate to="issues" replace />} />
          <Route path="/:slug/issues" element={<IssueStreamPage />} />
          <Route path="/:slug/issues/:issueId" element={<IssueDetailPage />} />
          <Route path="/:slug/issues/:issueId/events" element={<IssueEventsPage />} />
          <Route path="/:slug/settings" element={<ProjectSettingsLayout />}>
            <Route index element={<Navigate to="keys" replace />} />
            <Route path="general" element={<ProjectGeneralPage />} />
            <Route path="keys" element={<KeysPage />} />
            <Route path="artifact-tokens" element={<ArtifactTokensPage />} />
            <Route path="artifacts" element={<ArtifactsPage />} />
            <Route path="grouping" element={<GroupingRulesPage />} />
            <Route path="data-scrubbing" element={<DataScrubbingPage />} />
            <Route
              path="inbound-filters"
              element={
                <RequireOwner subject="inbound filters">
                  <InboundFiltersPage />
                </RequireOwner>
              }
            />
            <Route
              path="notifications"
              element={
                <RequireOwner subject="notifications">
                  <NotificationsPage />
                </RequireOwner>
              }
            />
            <Route
              path="trackers"
              element={
                <RequireOwner subject="issue trackers">
                  <TrackersPage />
                </RequireOwner>
              }
            />
          </Route>
          <Route path="*" element={<NotFoundPage />} />
        </Route>
      </Routes>
    </>
  );
}
