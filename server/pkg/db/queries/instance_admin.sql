-- name: ActivateInstanceAdminByEmail :execrows
UPDATE instance_admin
SET user_id = @user_id,
    status = 'active',
    activated_at = COALESCE(activated_at, now())
WHERE email = lower(btrim(@email))
  AND (user_id IS NULL OR user_id = @user_id);

-- name: IsInstanceAdmin :one
SELECT EXISTS (
    SELECT 1
    FROM instance_admin
    WHERE user_id = @user_id
      AND status = 'active'
);

-- name: IsInstanceAdminEmail :one
SELECT EXISTS (
    SELECT 1
    FROM instance_admin
    WHERE email = lower(btrim(@email))
);

-- name: ListInstanceAdmins :many
SELECT ia.email,
       ia.user_id,
       ia.status,
       ia.created_at,
       ia.activated_at,
       COALESCE(u.name, '') AS user_name,
       u.avatar_url
FROM instance_admin ia
LEFT JOIN "user" u ON u.id = ia.user_id
ORDER BY ia.created_at ASC, ia.email ASC;

-- name: GrantInstanceAdmin :one
INSERT INTO instance_admin (email, user_id, status, granted_by_user_id, activated_at)
VALUES (
    lower(btrim(@email)),
    (SELECT id FROM "user" WHERE lower(email) = lower(btrim(@email)) ORDER BY created_at ASC LIMIT 1),
    CASE WHEN EXISTS (SELECT 1 FROM "user" WHERE lower(email) = lower(btrim(@email)))
         THEN 'active' ELSE 'pending' END,
    @granted_by_user_id,
    CASE WHEN EXISTS (SELECT 1 FROM "user" WHERE lower(email) = lower(btrim(@email)))
         THEN now() ELSE NULL END
)
ON CONFLICT (email) DO UPDATE
SET user_id = EXCLUDED.user_id,
    status = EXCLUDED.status,
    granted_by_user_id = EXCLUDED.granted_by_user_id,
    activated_at = EXCLUDED.activated_at
RETURNING email, user_id, status, created_at, activated_at;

-- name: RevokeInstanceAdmin :one
DELETE FROM instance_admin
WHERE email = lower(btrim(@email))
  AND (
      status = 'pending'
      OR (SELECT count(*) FROM instance_admin WHERE status = 'active') > 1
  )
RETURNING email;

-- name: GetInstanceOverviewCounts :one
SELECT
    (SELECT count(*) FROM "user") AS user_count,
    (SELECT count(*) FROM workspace) AS workspace_count,
    (SELECT count(*) FROM issue) AS issue_count,
    (SELECT count(*) FROM issue WHERE status = 'blocked') AS blocked_issue_count,
    (SELECT count(*) FROM issue i WHERE i.status = 'done' OR EXISTS (
        SELECT 1 FROM issue_status s
        WHERE s.workspace_id = i.workspace_id AND s.key = i.status AND s.category = 'done'
    )) AS completed_issue_count,
    (SELECT count(*) FROM agent WHERE archived_at IS NULL) AS agent_count,
    (SELECT count(*) FROM agent_runtime) AS runtime_count,
    (SELECT count(*) FROM agent_task_queue) AS task_count,
    (SELECT count(*) FROM agent_task_queue WHERE status IN ('queued', 'dispatched', 'running', 'waiting_local_directory')) AS active_task_count,
    (SELECT count(*) FROM agent_task_queue WHERE status = 'running') AS running_task_count,
    (SELECT count(DISTINCT agent_id) FROM agent_task_queue WHERE status = 'running') AS running_agent_count,
    (SELECT count(DISTINCT issue_id) FROM agent_task_queue WHERE status = 'running') AS running_issue_count,
    (SELECT count(*) FROM agent_task_queue WHERE status = 'completed') AS completed_task_count,
    (SELECT count(*) FROM agent_task_queue WHERE status = 'failed') AS failed_task_count,
    COALESCE((SELECT sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens) FROM task_usage), 0)::bigint AS token_count;

-- name: ListInstanceTaskTrend :many
SELECT d.day::date AS day,
       count(DISTINCT t.id)::bigint AS task_count,
       count(DISTINCT t.id) FILTER (WHERE t.status = 'completed')::bigint AS completed_count,
       count(DISTINCT t.id) FILTER (WHERE t.status = 'failed')::bigint AS failed_count,
       COALESCE(sum(u.input_tokens + u.output_tokens + u.cache_read_tokens + u.cache_write_tokens), 0)::bigint AS token_count
FROM generate_series(current_date - 29, current_date, interval '1 day') d(day)
LEFT JOIN agent_task_queue t ON t.created_at >= d.day AND t.created_at < d.day + interval '1 day'
LEFT JOIN task_usage u ON u.task_id = t.id
GROUP BY d.day
ORDER BY d.day ASC;

-- name: ListInstanceUsers :many
SELECT u.id, u.name, u.email, u.avatar_url, u.created_at, u.updated_at,
       count(DISTINCT m.workspace_id)::bigint AS workspace_count,
       count(DISTINCT a.id)::bigint AS agent_count,
       (SELECT count(*) FROM agent_task_queue owner_task JOIN agent owner_agent ON owner_agent.id=owner_task.agent_id WHERE owner_agent.owner_id=u.id)::bigint AS task_count,
       COALESCE((SELECT sum(tu.input_tokens+tu.output_tokens+tu.cache_read_tokens+tu.cache_write_tokens) FROM task_usage tu JOIN agent_task_queue owner_task ON owner_task.id=tu.task_id JOIN agent owner_agent ON owner_agent.id=owner_task.agent_id WHERE owner_agent.owner_id=u.id),0)::bigint AS token_count,
       EXISTS (SELECT 1 FROM instance_admin ia WHERE ia.user_id = u.id AND ia.status = 'active') AS is_instance_admin
FROM "user" u
LEFT JOIN member m ON m.user_id = u.id
LEFT JOIN agent a ON a.owner_id = u.id AND a.archived_at IS NULL
WHERE @search::text = '' OR u.name ILIKE '%' || @search || '%' OR u.email ILIKE '%' || @search || '%'
GROUP BY u.id
ORDER BY u.created_at DESC
LIMIT @page_limit OFFSET @page_offset;

-- name: ListInstanceWorkspaces :many
WITH workspace_metrics AS (
    SELECT w.id, w.name, w.slug, w.issue_prefix, w.default_visible, w.created_at, w.updated_at,
           (SELECT owner_user.id FROM member owner_member JOIN "user" owner_user ON owner_user.id=owner_member.user_id WHERE owner_member.workspace_id=w.id AND owner_member.role='owner' ORDER BY owner_member.created_at ASC LIMIT 1) AS owner_id,
           COALESCE((SELECT owner_user.name FROM member owner_member JOIN "user" owner_user ON owner_user.id=owner_member.user_id WHERE owner_member.workspace_id=w.id AND owner_member.role='owner' ORDER BY owner_member.created_at ASC LIMIT 1),'') AS owner_name,
           COALESCE((SELECT owner_user.email FROM member owner_member JOIN "user" owner_user ON owner_user.id=owner_member.user_id WHERE owner_member.workspace_id=w.id AND owner_member.role='owner' ORDER BY owner_member.created_at ASC LIMIT 1),'') AS owner_email,
           count(DISTINCT m.user_id)::bigint AS member_count,
           count(DISTINCT a.id) FILTER (WHERE a.archived_at IS NULL)::bigint AS agent_count,
           count(DISTINCT i.id)::bigint AS issue_count,
           count(DISTINCT ar.id)::bigint AS runtime_count,
           count(DISTINCT t.id)::bigint AS task_count,
           COALESCE((SELECT sum(tu.input_tokens+tu.output_tokens+tu.cache_read_tokens+tu.cache_write_tokens) FROM task_usage tu JOIN agent_task_queue wt ON wt.id=tu.task_id JOIN issue wi ON wi.id=wt.issue_id WHERE wi.workspace_id=w.id),0)::bigint AS token_count
    FROM workspace w
    LEFT JOIN member m ON m.workspace_id = w.id
    LEFT JOIN agent a ON a.workspace_id = w.id
    LEFT JOIN issue i ON i.workspace_id = w.id
    LEFT JOIN agent_runtime ar ON ar.workspace_id = w.id
    LEFT JOIN agent_task_queue t ON t.issue_id = i.id
    WHERE (@search::text = '' OR w.name ILIKE '%' || @search || '%' OR w.slug ILIKE '%' || @search || '%')
      AND (sqlc.arg(user_id)::text = '' OR EXISTS (SELECT 1 FROM member filtered_member WHERE filtered_member.workspace_id=w.id AND filtered_member.user_id=sqlc.arg(user_id)::uuid))
    GROUP BY w.id
)
SELECT * FROM workspace_metrics
ORDER BY CASE WHEN @sort_by::text = 'issues' THEN issue_count END DESC,
         CASE WHEN @sort_by::text = 'tokens' THEN token_count END DESC,
         updated_at DESC
LIMIT @page_limit OFFSET @page_offset;

-- name: SetWorkspaceDefaultVisible :exec
UPDATE workspace
SET default_visible = @default_visible
WHERE id = @id;

-- name: ListInstanceAgents :many
SELECT a.id, a.name, a.status, a.runtime_mode, a.created_at, a.updated_at,
       w.id AS workspace_id, w.name AS workspace_name, w.slug AS workspace_slug,
       u.id AS owner_id, COALESCE(u.name, '') AS owner_name,
       ar.id AS runtime_id, ar.name AS runtime_name,
       count(DISTINCT t.id)::bigint AS task_count,
       count(DISTINCT t.id) FILTER (WHERE t.status = 'completed')::bigint AS completed_task_count,
       COALESCE((SELECT sum(tu.input_tokens+tu.output_tokens+tu.cache_read_tokens+tu.cache_write_tokens) FROM task_usage tu JOIN agent_task_queue at ON at.id=tu.task_id WHERE at.agent_id=a.id),0)::bigint AS token_count,
       ARRAY(
           SELECT count(day_task.id)::bigint
           FROM generate_series(current_date - 29, current_date, interval '1 day') d(day)
           LEFT JOIN agent_task_queue day_task
             ON day_task.agent_id = a.id
            AND day_task.created_at >= d.day
            AND day_task.created_at < d.day + interval '1 day'
           GROUP BY d.day
           ORDER BY d.day
       )::bigint[] AS activity_30d
FROM agent a
JOIN workspace w ON w.id = a.workspace_id
LEFT JOIN "user" u ON u.id = a.owner_id
JOIN agent_runtime ar ON ar.id = a.runtime_id
LEFT JOIN agent_task_queue t ON t.agent_id = a.id
WHERE a.archived_at IS NULL
  AND (@search::text = '' OR a.name ILIKE '%' || @search || '%' OR w.name ILIKE '%' || @search || '%')
  AND (@task_status::text = '' OR EXISTS (
      SELECT 1 FROM agent_task_queue filtered_task
      WHERE filtered_task.agent_id = a.id AND filtered_task.status = @task_status
  ))
GROUP BY a.id, w.id, u.id, ar.id
ORDER BY a.updated_at DESC
LIMIT @page_limit OFFSET @page_offset;

-- name: ListInstanceRuntimes :many
SELECT ar.id, ar.name, ar.provider, ar.runtime_mode, ar.status, ar.last_seen_at, ar.created_at, ar.updated_at,
       w.id AS workspace_id, w.name AS workspace_name, w.slug AS workspace_slug,
       u.id AS owner_id, COALESCE(u.name, '') AS owner_name,
       count(DISTINCT a.id) FILTER (WHERE a.archived_at IS NULL)::bigint AS agent_count,
       count(DISTINCT t.id)::bigint AS task_count,
       COALESCE((SELECT sum(tu.input_tokens+tu.output_tokens+tu.cache_read_tokens+tu.cache_write_tokens) FROM task_usage tu JOIN agent_task_queue rt ON rt.id=tu.task_id WHERE rt.runtime_id=ar.id),0)::bigint AS token_count
FROM agent_runtime ar
JOIN workspace w ON w.id = ar.workspace_id
LEFT JOIN "user" u ON u.id = ar.owner_id
LEFT JOIN agent a ON a.runtime_id = ar.id
LEFT JOIN agent_task_queue t ON t.runtime_id = ar.id
WHERE @search::text = '' OR ar.name ILIKE '%' || @search || '%' OR w.name ILIKE '%' || @search || '%'
GROUP BY ar.id, w.id, u.id
ORDER BY ar.updated_at DESC
LIMIT @page_limit OFFSET @page_offset;

-- name: ListActiveInstanceAdminUsers :many
-- The subset of @user_ids that holds an active instance-admin grant, with the
-- display name attached.
--
-- Used to flag comments an instance administrator left inside a workspace
-- they do not belong to, so the workspace's own members can tell an admin
-- remark from a colleague's — and to name them. The name has to travel with
-- the flag: the client resolves member names from the workspace member
-- directory, and an instance administrator is by definition in none, so
-- without this the comment renders as "Unknown". A pending grant has no
-- user_id yet, so it never matches.
SELECT ia.user_id, COALESCE(u.name, '') AS user_name
FROM instance_admin ia
JOIN "user" u ON u.id = ia.user_id
WHERE ia.user_id = ANY(@user_ids::uuid[])
  AND ia.status = 'active'
  AND ia.user_id IS NOT NULL;
