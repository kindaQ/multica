// Local mock backend for the admin issue surface.
//
// Enable by setting `NEXT_PUBLIC_API_URL=http://localhost:3000/api-mock`
// in `apps/web/.env.local` (no `remoteApiUrl` rewrite needed — the catch-all
// at `/api-mock/[...path]` serves every path the API client requests).
//
// The mock is intentionally narrow: only the endpoints the admin issue board
// and its surroundings touch. Adding a new endpoint is a one-liner here once
// the shape is known; this file is not a substitute for a real backend, just
// enough data to drive a visual review of the surface without standing up
// Postgres.

import { NextResponse } from "next/server";
import type { NextRequest } from "next/server";

const NOW = "2026-10-10T08:00:00.000Z";
const SLUG_ALPHA = "11111111-1111-1111-1111-111111111111";
const SLUG_BETA = "22222222-2222-2222-2222-222222222222";
const SLUG_GAMMA = "33333333-3333-3333-3333-333333333333";
const SLUG_DELTA = "44444444-4444-4444-4444-444444444444";

// The first account (`me`) is a member of Alpha only; the rest are not
// members of any workspace. This is what makes the swimlane lane badges show
// up as a mix of "writable" and "read-only".
const ME_ID = "00000000-0000-0000-0000-000000000001";

const ME = {
  id: ME_ID,
  email: "demo-admin@multica.local",
  name: "演示管理员",
  avatar_url: null,
  onboarded_at: "2025-01-01T00:00:00.000Z",
  onboarding_questionnaire: {},
  starter_content_state: "imported",
  language: "zh-CN",
  profile_description: "Mock 演示账号",
  timezone: "Asia/Shanghai",
  created_at: "2025-01-01T00:00:00.000Z",
  updated_at: NOW,
  is_instance_admin: true,
};

const WORKSPACES = [
  {
    id: SLUG_ALPHA, name: "Alpha 团队", slug: "alpha", issue_prefix: "ALP",
    description: null, context: null, settings: {}, repos: [],
    avatar_url: null, created_at: "2025-01-01T00:00:00.000Z", updated_at: NOW,
  },
  {
    id: SLUG_BETA, name: "Beta 内部系统", slug: "beta", issue_prefix: "BET",
    description: null, context: null, settings: {}, repos: [],
    avatar_url: null, created_at: "2025-02-01T00:00:00.000Z", updated_at: NOW,
  },
  {
    id: SLUG_GAMMA, name: "Gamma 公开产品", slug: "gamma", issue_prefix: "GAM",
    description: null, context: null, settings: {}, repos: [],
    avatar_url: null, created_at: "2025-03-01T00:00:00.000Z", updated_at: NOW,
  },
  {
    id: SLUG_DELTA, name: "Delta 试验场", slug: "delta", issue_prefix: "DEL",
    description: null, context: null, settings: {}, repos: [],
    avatar_url: null, created_at: "2025-04-01T00:00:00.000Z", updated_at: NOW,
  },
];

// Only Alpha shows me as a member; the rest are owned by other accounts. This
// is what powers the writable-vs-read-only chip badge on cards.
const WORKSPACES_MINE = [
  { id: SLUG_ALPHA, slug: "alpha", name: "Alpha 团队", role: "admin" },
];

const USERS = [
  { id: ME_ID, name: "演示管理员", email: "demo-admin@multica.local", avatar_url: null, created_at: "2025-01-01T00:00:00.000Z", updated_at: NOW, workspace_count: 1, agent_count: 2, task_count: 14, token_count: 184_233, is_instance_admin: true },
  { id: "00000000-0000-0000-0000-000000000010", name: "Aiden (Alpha 负责人)", email: "aiden@alpha.local", avatar_url: null, created_at: "2025-01-02T00:00:00.000Z", updated_at: NOW, workspace_count: 1, agent_count: 3, task_count: 27, token_count: 412_990, is_instance_admin: false },
  { id: "00000000-0000-0000-0000-000000000020", name: "Bea (Beta 负责人)", email: "bea@beta.local", avatar_url: null, created_at: "2025-02-05T00:00:00.000Z", updated_at: NOW, workspace_count: 1, agent_count: 1, task_count: 9, token_count: 88_410, is_instance_admin: false },
  { id: "00000000-0000-0000-0000-000000000030", name: "Cleo (Gamma 负责人)", email: "cleo@gamma.local", avatar_url: null, created_at: "2025-03-10T00:00:00.000Z", updated_at: NOW, workspace_count: 1, agent_count: 4, task_count: 41, token_count: 701_502, is_instance_admin: false },
  { id: "00000000-0000-0000-0000-000000000040", name: "Dax (Delta 负责人)", email: "dax@delta.local", avatar_url: null, created_at: "2025-04-02T00:00:00.000Z", updated_at: NOW, workspace_count: 1, agent_count: 0, task_count: 3, token_count: 12_340, is_instance_admin: false },
];

const AGENT_BY_WORKSPACE: Record<string, { id: string; name: string }[]> = {
  [SLUG_ALPHA]: [
    { id: "a1000000-0000-0000-0000-000000000001", name: "Alpha Planner" },
    { id: "a1000000-0000-0000-0000-000000000002", name: "Alpha Reviewer" },
  ],
  [SLUG_BETA]: [
    { id: "a2000000-0000-0000-0000-000000000001", name: "Beta Bot" },
  ],
  [SLUG_GAMMA]: [
    { id: "a3000000-0000-0000-0000-000000000001", name: "Gamma Support" },
    { id: "a3000000-0000-0000-0000-000000000002", name: "Gamma Triage" },
    { id: "a3000000-0000-0000-0000-000000000003", name: "Gamma Docs" },
  ],
  [SLUG_DELTA]: [],
};

const ADMIN_WORKSPACES = [
  { id: SLUG_ALPHA, name: "Alpha 团队", slug: "alpha", issue_prefix: "ALP", created_at: "2025-01-01T00:00:00.000Z", updated_at: NOW, owner_id: ME_ID, owner_name: "演示管理员", owner_email: "demo-admin@multica.local", member_count: 7, agent_count: 2, issue_count: 8, runtime_count: 1, task_count: 14, token_count: 184_233 },
  { id: SLUG_BETA, name: "Beta 内部系统", slug: "beta", issue_prefix: "BET", created_at: "2025-02-01T00:00:00.000Z", updated_at: NOW, owner_id: "00000000-0000-0000-0000-000000000020", owner_name: "Bea (Beta 负责人)", owner_email: "bea@beta.local", member_count: 3, agent_count: 1, issue_count: 5, runtime_count: 1, task_count: 9, token_count: 88_410 },
  { id: SLUG_GAMMA, name: "Gamma 公开产品", slug: "gamma", issue_prefix: "GAM", created_at: "2025-03-01T00:00:00.000Z", updated_at: NOW, owner_id: "00000000-0000-0000-0000-000000000030", owner_name: "Cleo (Gamma 负责人)", owner_email: "cleo@gamma.local", member_count: 12, agent_count: 3, issue_count: 7, runtime_count: 2, task_count: 41, token_count: 701_502 },
  { id: SLUG_DELTA, name: "Delta 试验场", slug: "delta", issue_prefix: "DEL", created_at: "2025-04-01T00:00:00.000Z", updated_at: NOW, owner_id: "00000000-0000-0000-0000-000000000040", owner_name: "Dax (Delta 负责人)", owner_email: "dax@delta.local", member_count: 2, agent_count: 0, issue_count: 3, runtime_count: 0, task_count: 3, token_count: 12_340 },
];

type IssueSeed = {
  workspaceId: string;
  number: number;
  title: string;
  status: string;
  priority: "urgent" | "high" | "medium" | "low" | "none";
  agentId: string | null;
  daysAgo: number;
  parentIndex?: number;
  directTaskCount: number;
  directTokenCount: number;
};

const ISSUE_SEEDS: IssueSeed[] = [
  { workspaceId: SLUG_ALPHA, number: 1, title: "新成员 Onboarding 文档补全", status: "in_progress", priority: "high", agentId: "a1000000-0000-0000-0000-000000000002", daysAgo: 1, directTaskCount: 4, directTokenCount: 18_201 },
  { workspaceId: SLUG_ALPHA, number: 2, title: "把 SSO 接入到新的 Okta tenant", status: "todo", priority: "urgent", agentId: null, daysAgo: 0, directTaskCount: 0, directTokenCount: 0 },
  { workspaceId: SLUG_ALPHA, number: 3, title: "调查 CI 流水线偶发卡住", status: "in_progress", priority: "medium", agentId: "a1000000-0000-0000-0000-000000000001", daysAgo: 4, parentIndex: 0, directTaskCount: 6, directTokenCount: 41_770 },
  { workspaceId: SLUG_ALPHA, number: 4, title: "把 SOPS 加密 secret 接入到 staging", status: "in_review", priority: "high", agentId: "a1000000-0000-0000-0000-000000000002", daysAgo: 2, directTaskCount: 3, directTokenCount: 9_488 },
  { workspaceId: SLUG_ALPHA, number: 5, title: "补 Issue 自动关联的 e2e 覆盖", status: "todo", priority: "low", agentId: null, daysAgo: 6, directTaskCount: 0, directTokenCount: 0 },
  { workspaceId: SLUG_ALPHA, number: 6, title: "审计旧工作流脚本的硬编码凭据", status: "blocked", priority: "urgent", agentId: "a1000000-0000-0000-0000-000000000001", daysAgo: 3, directTaskCount: 1, directTokenCount: 2_310 },
  { workspaceId: SLUG_ALPHA, number: 7, title: "准备 Q4 roadmap 复盘", status: "done", priority: "medium", agentId: null, daysAgo: 10, directTaskCount: 0, directTokenCount: 0 },
  { workspaceId: SLUG_ALPHA, number: 8, title: "清理超过 90 天的 issue 列表", status: "cancelled", priority: "none", agentId: null, daysAgo: 30, directTaskCount: 0, directTokenCount: 0 },

  { workspaceId: SLUG_BETA, number: 1, title: "把内部 wiki 迁到新域名", status: "in_progress", priority: "high", agentId: "a2000000-0000-0000-0000-000000000001", daysAgo: 5, directTaskCount: 5, directTokenCount: 22_104 },
  { workspaceId: SLUG_BETA, number: 2, title: "替换旧的 LDAP 同步脚本", status: "todo", priority: "medium", agentId: null, daysAgo: 2, directTaskCount: 0, directTokenCount: 0 },
  { workspaceId: SLUG_BETA, number: 3, title: "调查工资单导出偶发 NPE", status: "blocked", priority: "urgent", agentId: "a2000000-0000-0000-0000-000000000001", daysAgo: 1, directTaskCount: 2, directTokenCount: 4_602 },
  { workspaceId: SLUG_BETA, number: 4, title: "审批流重做：把主管审签拆出来", status: "in_review", priority: "high", agentId: null, daysAgo: 7, directTaskCount: 1, directTokenCount: 1_204 },
  { workspaceId: SLUG_BETA, number: 5, title: "归档 2024 年的合规材料", status: "backlog", priority: "low", agentId: null, daysAgo: 14, directTaskCount: 0, directTokenCount: 0 },

  { workspaceId: SLUG_GAMMA, number: 1, title: "工单按客户分级 + 升级路径", status: "in_progress", priority: "urgent", agentId: "a3000000-0000-0000-0000-000000000001", daysAgo: 0, directTaskCount: 9, directTokenCount: 88_200 },
  { workspaceId: SLUG_GAMMA, number: 2, title: "三档 SLA 报表的初稿", status: "in_review", priority: "high", agentId: "a3000000-0000-0000-0000-000000000002", daysAgo: 1, directTaskCount: 6, directTokenCount: 33_440 },
  { workspaceId: SLUG_GAMMA, number: 3, title: "把 docs 站点换成新模板", status: "todo", priority: "medium", agentId: "a3000000-0000-0000-0000-000000000003", daysAgo: 8, directTaskCount: 0, directTokenCount: 0 },
  { workspaceId: SLUG_GAMMA, number: 4, title: "归档已结案的旧工单", status: "backlog", priority: "low", agentId: null, daysAgo: 20, directTaskCount: 0, directTokenCount: 0 },
  { workspaceId: SLUG_GAMMA, number: 5, title: "排查移动端中文输入法偶发丢字", status: "in_progress", priority: "high", agentId: "a3000000-0000-0000-0000-000000000001", daysAgo: 2, directTaskCount: 12, directTokenCount: 142_005 },
  { workspaceId: SLUG_GAMMA, number: 6, title: "用户反馈页：补充字段", status: "todo", priority: "medium", agentId: "a3000000-0000-0000-0000-000000000002", daysAgo: 4, directTaskCount: 0, directTokenCount: 0 },
  { workspaceId: SLUG_GAMMA, number: 7, title: "把积分体系 v2 落地到数据库", status: "blocked", priority: "urgent", agentId: "a3000000-0000-0000-0000-000000000001", daysAgo: 1, parentIndex: 0, directTaskCount: 4, directTokenCount: 12_004 },

  { workspaceId: SLUG_DELTA, number: 1, title: "新实验：本地 LLM 兜底", status: "in_progress", priority: "medium", agentId: null, daysAgo: 6, directTaskCount: 2, directTokenCount: 8_400 },
  { workspaceId: SLUG_DELTA, number: 2, title: "淘汰 Pinecone，改用 pgvector", status: "todo", priority: "low", agentId: null, daysAgo: 12, directTaskCount: 0, directTokenCount: 0 },
  { workspaceId: SLUG_DELTA, number: 3, title: "试点代码评审 agent", status: "cancelled", priority: "none", agentId: null, daysAgo: 30, directTaskCount: 1, directTokenCount: 3_940 },
];

const workspacePrefix = (workspaceId: string): string =>
  ADMIN_WORKSPACES.find((workspace) => workspace.id === workspaceId)?.issue_prefix ?? "MUL";

const workspaceName = (workspaceId: string): string =>
  ADMIN_WORKSPACES.find((workspace) => workspace.id === workspaceId)?.name ?? "Unknown";

const workspaceSlug = (workspaceId: string): string =>
  ADMIN_WORKSPACES.find((workspace) => workspace.id === workspaceId)?.slug ?? "unknown";

function buildIssues() {
  const issueIdsByKey = new Map<string, string>();
  const issues = ISSUE_SEEDS.map((seed, index) => {
    const id = `f0000000-0000-0000-0000-${String(index).padStart(12, "0")}`;
    issueIdsByKey.set(`${seed.workspaceId}:${seed.number}`, id);
    const created = new Date(Date.parse(NOW) - seed.daysAgo * 24 * 3600 * 1000);
    const updated = new Date(Date.parse(NOW) - Math.max(0, seed.daysAgo - 1) * 24 * 3600 * 1000);
    const completed = seed.status === "done" ? updated.toISOString() : null;
    const agents = AGENT_BY_WORKSPACE[seed.workspaceId] ?? [];
    const agent = seed.agentId
      ? agents.find((item) => item.id === seed.agentId) ?? null
      : null;
    const parentKey = seed.parentIndex !== undefined ? ISSUE_SEEDS[seed.parentIndex] : undefined;
    const parentId = parentKey ? issueIdsByKey.get(`${parentKey.workspaceId}:${parentKey.number}`) ?? null : null;
    return {
      id,
      parent_issue_id: parentId,
      depth: parentId ? 1 : 0,
      number: seed.number,
      key: `${workspacePrefix(seed.workspaceId)}-${seed.number}`,
      title: seed.title,
      status: seed.status,
      priority: seed.priority,
      created_at: created.toISOString(),
      updated_at: updated.toISOString(),
      workspace_id: seed.workspaceId,
      workspace_name: workspaceName(seed.workspaceId),
      workspace_slug: workspaceSlug(seed.workspaceId),
      agent_id: agent?.id ?? null,
      agent_name: agent?.name ?? "",
      completed_at: completed,
      direct_task_count: seed.directTaskCount,
      direct_token_count: seed.directTokenCount,
      subtree_task_count: seed.directTaskCount,
      subtree_token_count: seed.directTokenCount,
    };
  });
  return issues;
}

const ALL_ISSUES = buildIssues();

function applyIssueFilters(req: NextRequest) {
  const search = req.nextUrl.searchParams.get("search")?.trim() ?? "";
  const workspaceId = req.nextUrl.searchParams.get("workspace_id")?.trim() ?? "";
  const ownerUserId = req.nextUrl.searchParams.get("owner_user_id")?.trim() ?? "";
  const agentId = req.nextUrl.searchParams.get("agent_id")?.trim() ?? "";
  const status = req.nextUrl.searchParams.get("status")?.trim() ?? "";
  const taskStatus = req.nextUrl.searchParams.get("task_status")?.trim() ?? "";

  // workspace_id is a comma-separated list (added 2026-10-10 — multi-workspace
  // chip filter on the admin issue board). Empty = no filter.
  const workspaceIds = workspaceId
    ? workspaceId.split(",").map((item) => item.trim()).filter(Boolean)
    : [];

  // owner_user_id maps a workspace-level owner filter to the workspace list.
  // An empty value means "all"; any value narrows to workspaces whose owner_id
  // matches, mirroring the real backend's `($4::text='' OR EXISTS ... fa.owner_id=$4)`.
  const ownerWorkspaces = ownerUserId
    ? new Set(ADMIN_WORKSPACES.filter((workspace) => workspace.owner_id === ownerUserId).map((workspace) => workspace.id))
    : null;

  return ALL_ISSUES.filter((issue) => {
    if (workspaceIds.length > 0 && !workspaceIds.includes(issue.workspace_id)) return false;
    if (ownerWorkspaces && !ownerWorkspaces.has(issue.workspace_id)) return false;
    if (agentId && issue.agent_id !== agentId) return false;
    if (status && issue.status !== status) return false;
    if (taskStatus && issue.direct_task_count === 0) return false;
    if (search) {
      const haystack = `${issue.key} ${issue.title}`.toLowerCase();
      if (!haystack.includes(search.toLowerCase())) return false;
    }
    return true;
  });
}

function overview() {
  const total = ALL_ISSUES.length;
  const running = ALL_ISSUES.filter((issue) => issue.status === "in_progress" || issue.status === "in_review").length;
  const completed = ALL_ISSUES.filter((issue) => issue.status === "done").length;
  const failed = ALL_ISSUES.filter((issue) => issue.status === "blocked" || issue.status === "cancelled").length;
  const tokens = ALL_ISSUES.reduce((sum, issue) => sum + issue.direct_token_count, 0);
  const tasks = ALL_ISSUES.reduce((sum, issue) => sum + issue.direct_task_count, 0);
  return {
    counts: {
      user_count: USERS.length,
      workspace_count: ADMIN_WORKSPACES.length,
      issue_count: total,
      agent_count: Object.values(AGENT_BY_WORKSPACE).reduce((sum, list) => sum + list.length, 0),
      runtime_count: 4,
      task_count: tasks,
      active_task_count: tasks,
      running_task_count: tasks,
      running_agent_count: Object.values(AGENT_BY_WORKSPACE).reduce((sum, list) => sum + list.length, 0),
      running_issue_count: running,
      completed_task_count: ALL_ISSUES.filter((issue) => issue.direct_task_count > 0 && issue.status === "done").length,
      failed_task_count: failed,
      token_count: tokens,
    },
    trend: [],
    issue_trend: [],
    tool_analytics: { summary: { call_count: 0, result_count: 0, task_count: 0, failed_task_count: 0, failed_task_rate: 0, unique_tool_count: 0 }, top_tools: [], trend: [] },
  };
}

function notFound() {
  return NextResponse.json({ error: "not found" }, { status: 404 });
}

// Product-side issue detail used by the shared IssueDetail component on
// `/admin/issues/{id}`. Builds the same IssueSchema shape the real backend
// returns. Description / properties are lightly populated so the page has
// something to render; everything heavy (comments, attachments, etc.) is
// answered by stub branches below.
function issueDetailResponse(id: string) {
  const found = ALL_ISSUES.find((issue) => issue.id === id);
  if (!found) return notFound();
  const seed = ISSUE_SEEDS.find((seed) => seed.workspaceId === found.workspace_id && seed.number === found.number);
  const prefix = workspacePrefix(found.workspace_id);
  const description = [
    "## 背景",
    "",
    seed ? `${found.title} 是 ${found.workspace_name} 当前季度的一个例行跟进项。` : `${found.title}`,
    "",
    "## 当前进展",
    "",
    "- 已完成问题定义与影响范围评估",
    "- 与负责人同步过处理路径，待执行推进",
    "- 暂未触发 Agent 自动处理",
  ].join("\n");
  return NextResponse.json({
    id: found.id,
    workspace_id: found.workspace_id,
    number: found.number,
    identifier: `${prefix}-${found.number}`,
    title: found.title,
    description,
    status: found.status,
    status_category: found.status,
    priority: found.priority,
    assignee_type: found.agent_id ? "agent" : null,
    assignee_id: found.agent_id,
    creator_type: "user",
    creator_id: ME_ID,
    parent_issue_id: null,
    project_id: null,
    position: 0,
    stage: null,
    start_date: null,
    due_date: null,
    metadata: {},
    properties: {},
    reactions: [],
    labels: [],
    created_at: found.created_at,
    updated_at: found.updated_at,
    revision: 1,
    last_activity_at: found.updated_at,
  });
}

// Instance-admin dimension detail for issues. Reuses the admin list view's
// entity shape but extends it with `workspace_id` / `workspace_slug` so the
// admin-side issue detail page can publish the workspace to the platform
// singleton before mounting the product IssueDetail.
function issueDimensionResponse(id: string) {
  const found = ALL_ISSUES.find((issue) => issue.id === id);
  if (!found) return notFound();
  const prefix = workspacePrefix(found.workspace_id);
  return NextResponse.json({
    entity: {
      id: found.id,
      dimension: "issue",
      name: `${prefix}-${found.number} ${found.title}`,
      subtitle: found.workspace_name,
      workspace_id: found.workspace_id,
      workspace_slug: workspaceSlug(found.workspace_id),
    },
    summary: {
      task_count: found.direct_task_count,
      completed_task_count: 0,
      failed_task_count: 0,
      input_tokens: 0,
      output_tokens: 0,
      cache_read_tokens: 0,
      cache_write_tokens: 0,
      token_count: found.direct_token_count,
    },
    trend: [],
  });
}

export async function GET(req: NextRequest, { params }: { params: Promise<{ path: string[] }> }) {
  const { path } = await params;
  const segments = (path ?? []).map((segment) => String(segment));
  const [group, endpoint] = segments;

  if (group === "api") {
    switch (endpoint) {
      case "me":
        return NextResponse.json(ME);
      case "config":
        // Mirrors the real backend's AppConfigResponse so the lenient schema
        // accepts it; any field left undefined lands on a default.
        return NextResponse.json({
          cdn_domain: "",
          cdn_signed: false,
          allow_signup: true,
          google_client_id: "",
          daemon_server_url: "",
          daemon_app_url: "",
          workspace_creation_disabled: false,
          vcs_integration_available: false,
          local_worktree_supported: true,
          feature_flags: {},
          server_version: "mock",
        });
      case "workspaces":
        // `api.listWorkspaces` returns the array directly (no envelope),
        // unlike the `/api/admin/workspaces` shape used by the admin pages.
        return NextResponse.json(WORKSPACES_MINE);
      // IssueDetail sub-queries used by the shared detail component. Each
      // returns an empty / minimal shape so the panel renders without error.
      case "comments":
        return NextResponse.json({ comments: [] });
      case "labels":
        return NextResponse.json([]);
      case "properties":
        return NextResponse.json({ properties: [] });
      // Workspace-scoped list endpoints used by the shared IssueDetail
      // (members, agents, issue list, project properties). Empty stubs.
      case "agents": {
        // Real backend returns the agent array directly (no envelope).
        // `api.listAgents` parses query string, so resolve the workspace from
        // either segments[2] (legacy path form) or the `workspace_id` query.
        const wsId = segments[2]
          ?? req.nextUrl.searchParams.get("workspace_id")
          ?? "";
        const agents = (AGENT_BY_WORKSPACE[wsId] ?? []).map((agent) => ({
          id: agent.id, name: agent.name, status: "active", runtime_mode: "managed",
          workspace_id: wsId, archived_at: null,
        }));
        return NextResponse.json(agents);
      }
      case "issues": {
        // Product issue API used by the shared IssueDetail component. Only
        // the admin-side admin/issues/{id} path actually navigates here in
        // the mock — IssueDetail's many sub-queries (comments, timeline,
        // attachments, properties, labels, members, agents) are answered
        // by stub branches further down in this handler.
        const id = segments[2];
        if (id) {
          // /api/issues/{id}/{sub} — comments / timeline / properties /
          // attachments / labels / active-task / etc. — empty stub.
          if (segments[3]) {
            if (segments[3] === "comments") return NextResponse.json({ comments: [] });
            if (segments[3] === "timeline") {
              // Stuff in enough fake timeline events to overflow the detail
              // page's scroll container — admins rely on the floating
              // scroll-to-top / scroll-to-bottom buttons that the product
              // IssueDetail reveals only when the container is taller than
              // the viewport. Fields follow TimelineEntrySchema.
              const now = Date.now();
              const events = Array.from({ length: 40 }).map((_, i) => ({
                id: `evt-${id}-${i}`,
                type: i % 2 === 0 ? "comment" : "status_changed",
                actor_type: i % 3 === 0 ? "user" : "agent",
                actor_id: i % 3 === 0 ? ME_ID : "agent-stub",
                created_at: new Date(now - i * 60_000).toISOString(),
                content: i % 2 === 0
                  ? `占位时间线条目 #${i + 1}：用于让 issue 详情页的 scroll 容器溢出，验证管理员视角下产品 IssueDetail 的浮动上下箭头按钮是否正常显示。`
                  : undefined,
                action: i % 2 === 0 ? undefined : "status_changed",
                details: i % 2 === 0 ? undefined : { from: "todo", to: "in_progress" },
              }));
              return NextResponse.json(events);
            }
            if (segments[3] === "properties") return NextResponse.json({ values: {} });
            if (segments[3] === "attachments") return NextResponse.json({ attachments: [] });
            if (segments[3] === "active-task") return NextResponse.json({ active_task: null });
            if (segments[3] === "reactions") return NextResponse.json([]);
            if (segments[3] === "subscribers") return NextResponse.json([]);
            if (segments[3] === "task-runs") return NextResponse.json({ tasks: [] });
            return notFound();
          }
          return issueDetailResponse(id);
        }
        return NextResponse.json({ issues: ALL_ISSUES, total: ALL_ISSUES.length });
      }
      case "admin":
        switch (segments[2]) {
          case "overview":
            return NextResponse.json(overview());
          case "users":
            return NextResponse.json({ users: USERS });
          case "workspaces":
            return NextResponse.json({ workspaces: ADMIN_WORKSPACES });
          case "issues": {
            const id = segments[3];
            if (id) return issueDimensionResponse(id);
            return NextResponse.json({ issues: applyIssueFilters(req) });
          }
          default:
            return notFound();
        }
      default:
        return notFound();
    }
  }
  return notFound();
}

export async function POST(req: NextRequest, { params }: { params: Promise<{ path: string[] }> }) {
  // Mock POSTs swallow analytics beacons. The real backend records client
  // runtime snapshots; the mock just needs to keep the page from 405ing.
  const { path } = await params;
  const segments = (path ?? []).map((segment) => String(segment));
  if (segments[0] === "api" && segments[1] === "client-usage") {
    return NextResponse.json({ ok: true });
  }
  return notFound();
}