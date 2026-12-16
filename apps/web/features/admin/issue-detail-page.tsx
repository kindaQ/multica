"use client";

import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { setCurrentWorkspace } from "@multica/core/platform";
import { instanceDimensionOptions } from "@multica/core/admin";
import {
  IssueDetail,
  IssueDetailSkeleton,
} from "@multica/views/issues/components";
import { ErrorBoundary } from "@multica/ui/components/common/error-boundary";
import { Button } from "@multica/ui/components/ui/button";
import { useNavigation } from "@multica/views/navigation";
import {
  paths,
  WorkspaceOverrideProvider,
  WorkspacePathsProvider,
  type WorkspacePaths,
} from "@multica/core/paths";
import type { Workspace } from "@multica/core/types";
import { ArrowLeft } from "@multica/ui/icons";

/**
 * Admin-side issue detail page. Mirrors the product's `/{ws}/issues/{id}`
 * surface so a viewer who lands here from the instance-admin issue board
 * sees the same title bar, description, comments, properties and
 * attachments that the workspace's own members see.
 *
 * The admin URL has no workspace segment, so before mounting the shared
 * `IssueDetail` we resolve the issue's workspace through the admin
 * dimension endpoint, publish the slug/id to the platform singleton for
 * the data layer, and inject a `WorkspaceOverrideProvider` (slug + identity
 * for `useCurrentWorkspace` / `useWorkspaceId`) and `WorkspacePathsProvider`
 * (precomputed paths for `useWorkspacePaths`) so the product components
 * resolve their hooks without a `/[workspaceSlug]/...` URL segment.
 *
 * The server-side workspace membership middleware lets instance admins
 * through with a synthetic member (`buildMiddleware` in workspace.go),
 * so the product `api.getIssue` and its companions succeed without the
 * caller being a real workspace member. The detail UI may still surface
 * its built-in write affordances; that read/write split is a separate
 * concern.
 */
export function AdminIssueDetailPage({ id }: { id: string }) {
  return (
    <ErrorBoundary resetKeys={[id]}>
      <AdminIssueDetailBody id={id} />
    </ErrorBoundary>
  );
}

function AdminIssueDetailBody({ id }: { id: string }) {
  const nav = useNavigation();
  const dimension = useQuery(instanceDimensionOptions("issues", id));
  const entity = dimension.data?.entity;

  // The api client stamps every product request with X-Workspace-Slug read
  // from the platform singleton, and the server resolves the workspace from
  // that header BEFORE any workspace_id query param. So the singleton has to
  // name THIS issue's workspace before the detail surface mounts — otherwise
  // the first batch of requests lands in whichever workspace the admin was
  // in before, and the server answers 404 for the issue, the statuses and the
  // agent list.
  //
  // React runs a child's effect before its parent's, so publishing the
  // workspace in an effect here is too late: IssueDetail's own effects have
  // already fired. The `workspaceReady` flag is what closes the gap — the
  // surface stays unmounted until the singleton actually names this
  // workspace.
  const [workspaceReady, setWorkspaceReady] = useState(false);
  useEffect(() => {
    if (!entity?.workspace_slug || !entity.workspace_id) {
      setWorkspaceReady(false);
      return;
    }
    setCurrentWorkspace(entity.workspace_slug, entity.workspace_id);
    setWorkspaceReady(true);
  }, [entity?.workspace_slug, entity?.workspace_id]);

  // The detail component reads the current workspace through hooks that
  // normally resolve from the workspace list. Build a stub identity here
  // so those hooks return a non-null Workspace under the admin URL. Only
  // the slug and id carry real information; the other fields satisfy the
  // type contract and are never rendered in this surface. Both memos must
  // run on every render — they sit before any conditional return so hook
  // order is stable.
  const overrideWorkspace = useMemo<Workspace | null>(() => {
    if (!entity?.workspace_slug || !entity.workspace_id) return null;
    return {
      id: entity.workspace_id,
      slug: entity.workspace_slug,
      name: entity.workspace_slug,
      description: null,
      context: null,
      settings: {},
      repos: [],
      issue_prefix: "",
      avatar_url: null,
      created_at: "",
      updated_at: "",
    };
  }, [entity?.workspace_slug, entity?.workspace_id]);

  // The shared IssueDetail builds every in-page issue link (subtasks, the
  // parent breadcrumb, comment sub-issue previews) from `useWorkspacePaths`.
  // The product table emits /{slug}/issues/{id}, which an instance admin
  // cannot follow: they are not a member of that workspace, so the product
  // guard renders "工作区不可用". Reroute the issue entry points at the admin
  // surface so admin-to-admin navigation stays inside the admin tree. Every
  // other destination (agents, projects, settings) keeps the product path —
  // an admin who needs those uses the admin console's own pages.
  const detailPaths = useMemo<WorkspacePaths | null>(() => {
    if (!entity?.workspace_slug) return null;
    const scoped = paths.workspace(entity.workspace_slug);
    return {
      ...scoped,
      root: () => paths.admin.issues(),
      issues: () => paths.admin.issues(),
      issueDetail: (issueId: string) => paths.admin.issue(issueId),
    };
  }, [entity?.workspace_slug]);

  if (dimension.isLoading || !workspaceReady) {
    return (
      <div className="flex h-full min-h-0 flex-col px-5 py-7 lg:px-8 lg:py-8">
        <IssueDetailSkeleton />
      </div>
    );
  }

  if (dimension.isError || !entity || entity.dimension !== "issue") {
    return (
      <div className="flex h-full min-h-0 flex-col px-5 py-7 lg:px-8 lg:py-8">
        <BackToAdminIssues />
        <div className="rounded-xl border border-white/[0.09] bg-white/[0.045] p-8 text-center text-body text-white/55">
          未找到该 issue（可能已被删除或无权访问）。
        </div>
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col px-5 py-7 lg:px-8 lg:py-8">
      <BackToAdminIssues />
      <div className="min-h-0 flex-1">
        {overrideWorkspace && detailPaths ? (
          <WorkspaceOverrideProvider
            slug={overrideWorkspace.slug}
            workspace={overrideWorkspace}
          >
            <WorkspacePathsProvider paths={detailPaths}>
              <IssueDetail issueId={entity.id} />
            </WorkspacePathsProvider>
          </WorkspaceOverrideProvider>
        ) : (
          <IssueDetail issueId={entity.id} />
        )}
      </div>
    </div>
  );
}

function BackToAdminIssues() {
  const nav = useNavigation();
  return (
    <div className="mb-4">
      <Button
        variant="ghost"
        size="sm"
        onClick={() => nav.replace(paths.admin.issues())}
        className="text-white/60 hover:bg-white/8 hover:text-white"
      >
        <ArrowLeft className="size-3.5" />
        返回 Issue 看板
      </Button>
    </div>
  );
}
