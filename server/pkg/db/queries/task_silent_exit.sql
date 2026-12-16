-- name: ListSilentExitMonitorWorkspaces :many
SELECT id, settings
FROM workspace
WHERE settings @> '{"task_silent_exit_monitor":{"enabled":true}}'::jsonb
ORDER BY id;

-- name: ListSilentExitCandidates :many
-- Keep alerted candidates until their underlying obligation is resolved. This
-- lets the monitor coalesce outstanding work per issue without a new state table.
WITH candidates AS (
SELECT
    t.id AS task_id,
    w.id AS workspace_id,
    t.issue_id,
    t.agent_id,
    t.completed_at,
    i.status AS issue_status,
    i.title AS issue_title,
    i.number AS issue_number,
    w.issue_prefix,
    w.slug AS workspace_slug,
    a.name AS agent_name,
    CASE
        WHEN t.delegated_from_task_id IS NULL THEN 'user_reply'
        ELSE 'workflow_handoff'
    END AS detection_kind,
    last_output.id AS comment_id,
    COALESCE(last_output.id, t.trigger_comment_id) AS parent_comment_id,
    COALESCE(last_output.content, NULLIF(t.result->>'output', ''), '') AS last_progress,
    last_output.created_at AS last_progress_at,
    EXISTS (
        SELECT 1 FROM channel_delivery alert
        WHERE alert.workspace_id = w.id AND alert.issue_id = t.issue_id
          AND alert.request_key = 'task-watchdog:silent-exit:' || t.id::text
          AND EXISTS (SELECT 1 FROM channel_delivery_message sent WHERE sent.delivery_id = alert.id AND sent.status = 'sent')
    ) AS already_alerted
FROM agent_task_queue t
JOIN issue i ON i.id = t.issue_id
JOIN workspace w ON w.id = i.workspace_id
JOIN agent a ON a.id = t.agent_id
LEFT JOIN LATERAL (
    SELECT c.id, c.content, c.created_at
    FROM comment c
    WHERE c.source_task_id = t.id
      AND c.workspace_id = w.id
      AND c.issue_id = t.issue_id
      AND c.author_type = 'agent'
      AND c.type = 'comment'
      AND c.content NOT LIKE '⚠️ 工作流可能已静默停止%'
      AND c.content NOT LIKE '⚠️ 工作流可能异常停止，请关注%'
      -- A comment that already reached Feishu is not missing user-visible
      -- progress. Keep looking for a later/other unsent comment instead of
      -- quoting the delivered notification back in a watchdog alert.
      AND NOT EXISTS (
          SELECT 1
          FROM channel_delivery_message delivered_message
          JOIN channel_delivery delivered_delivery
            ON delivered_delivery.id = delivered_message.delivery_id
           AND delivered_delivery.workspace_id = w.id
           AND delivered_delivery.issue_id = t.issue_id
           AND delivered_delivery.route_type = 'issue'
          WHERE delivered_message.source_comment_id = c.id
            AND delivered_message.status = 'sent'
      )
    ORDER BY c.created_at DESC, c.id DESC
    LIMIT 1
) last_output ON TRUE
LEFT JOIN LATERAL (
    -- A single task may receive several handoffs. Its attribution parent is
    -- mutable; planned inputs and claim-time receipts preserve those handoffs.
    SELECT count(*) AS total, count(*) FILTER (WHERE NOT EXISTS (
        SELECT 1 FROM agent_task_queue receiver
        WHERE receiver.issue_id = t.issue_id
          AND receiver.agent_id = target.agent_id
          AND receiver.id <> t.id
          AND receiver.status IN ('queued', 'dispatched', 'running', 'waiting_local_directory', 'deferred', 'completed')
          AND (
              target.comment_id = ANY(receiver.delivered_comment_ids)
              OR (
                  (receiver.status IN ('queued', 'dispatched', 'running', 'waiting_local_directory')
                   OR (receiver.status = 'deferred' AND receiver.context->>'channel_issue_media_pending' = 'true'))
                  AND (receiver.trigger_comment_id = target.comment_id OR target.comment_id = ANY(receiver.coalesced_comment_ids))
              )
          )
    )) AS missing
    FROM (
        SELECT c.id AS comment_id, recipient.id AS agent_id
        FROM comment c
        CROSS JOIN LATERAL regexp_matches(c.content, 'mention://(agent|squad)/([0-9a-fA-F-]+)', 'g') AS mention(parts)
        JOIN agent recipient ON recipient.workspace_id = w.id AND (
            (mention.parts[1] = 'agent' AND recipient.id::text = lower(mention.parts[2]))
            OR (mention.parts[1] = 'squad' AND EXISTS (
                SELECT 1 FROM squad s WHERE s.workspace_id = w.id
                  AND s.id::text = lower(mention.parts[2]) AND s.leader_id = recipient.id
            ))
        )
        WHERE c.source_task_id = t.id AND c.issue_id = t.issue_id
          AND c.workspace_id = w.id AND c.author_type = 'agent' AND c.type = 'comment'
          AND c.content NOT LIKE '⚠️ 工作流可能已静默停止%'
          AND c.content NOT LIKE '⚠️ 工作流可能异常停止，请关注%'
    ) target
) handoffs ON TRUE
WHERE w.id = @workspace_id
  AND (sqlc.narg('issue_id')::uuid IS NULL OR t.issue_id = sqlc.narg('issue_id')::uuid)
  AND issue_effective_status(w.id, i.status) NOT IN ('done', 'cancelled')
  AND NOT EXISTS (
      SELECT 1 FROM agent_task_queue stopped
      WHERE stopped.issue_id = t.issue_id AND stopped.status = 'cancelled'
        AND stopped.cancelled_by_type = 'member'
        AND NOT EXISTS (
            SELECT 1 FROM agent_task_queue resumed
            WHERE resumed.issue_id = t.issue_id AND resumed.created_at > stopped.completed_at
              AND resumed.originator_source = 'direct_human'
              AND resumed.trigger_evidence_kind IN ('comment', 'issue_assignment', 'rerun')
              AND resumed.retry_of_task_id IS NULL
        )
  )
  AND t.autopilot_run_id IS NULL
  AND t.trigger_evidence_kind IS DISTINCT FROM 'workflow_check'
  AND NOT EXISTS (
      SELECT 1 FROM agent_task_queue checked
      WHERE checked.issue_id = t.issue_id AND checked.trigger_evidence_kind = 'workflow_check'
        AND checked.trigger_evidence_ref_id = t.id
  )
  -- Work already in flight takes precedence over a housekeeping check.
  AND NOT EXISTS (
      SELECT 1 FROM agent_task_queue active WHERE active.issue_id = t.issue_id
        AND active.status IN ('queued', 'dispatched', 'running', 'waiting_local_directory', 'deferred')
  )
  -- A later business run owns the next closeout, even after it has completed.
  AND NOT EXISTS (
      SELECT 1 FROM agent_task_queue newer WHERE newer.issue_id = t.issue_id
        AND newer.trigger_evidence_kind IS DISTINCT FROM 'workflow_check'
        AND newer.status = 'completed' AND newer.completed_at > t.completed_at
  )
  AND NOT EXISTS (
      SELECT 1 FROM activity_log evaluation
      WHERE evaluation.issue_id = t.issue_id AND evaluation.actor_type = 'agent'
        AND evaluation.actor_id = t.agent_id AND evaluation.action = 'squad_leader_evaluated'
        AND evaluation.details->>'task_id' = t.id::text AND evaluation.details->>'outcome' = 'no_action'
  )
  -- Old watchdog comments were agent-authored and could accidentally dispatch
  -- tasks through quoted mentions. Those tasks are monitoring noise themselves.
  AND NOT EXISTS (
      SELECT 1 FROM comment trigger WHERE trigger.id = t.trigger_comment_id
        AND trigger.author_type IN ('agent', 'system')
        AND (trigger.content LIKE '⚠️ 工作流可能已静默停止%' OR trigger.content LIKE '⚠️ 工作流可能异常停止，请关注%')
  )
  AND t.status = 'completed'
  AND t.issue_id IS NOT NULL
  AND t.completed_at >= @completed_after
  AND t.completed_at <= @completed_before
  AND (handoffs.total = 0 OR handoffs.missing > 0)
  AND (handoffs.missing > 0 OR NOT EXISTS (
      SELECT 1 FROM agent_task_queue successor
      WHERE successor.issue_id = t.issue_id AND successor.delegated_from_task_id = t.id
        AND (successor.status IN ('queued', 'dispatched', 'running', 'waiting_local_directory', 'completed')
             OR (successor.status = 'deferred' AND successor.context->>'channel_issue_media_pending' = 'true'))
  ))
  AND (handoffs.missing > 0 OR NOT EXISTS (
      SELECT 1
      FROM comment outcome_comment
      JOIN channel_delivery_message outcome_message
        ON outcome_message.source_comment_id = outcome_comment.id AND outcome_message.status = 'sent'
      JOIN channel_delivery outcome_delivery
        ON outcome_delivery.id = outcome_message.delivery_id
       AND outcome_delivery.workspace_id = w.id AND outcome_delivery.issue_id = t.issue_id
       AND outcome_delivery.route_type = 'issue' AND outcome_delivery.reply_policy = 'issue_route'
      LEFT JOIN activity_log notification
        ON notification.id = outcome_delivery.id AND notification.action = 'channel_notification'
       AND notification.workspace_id = w.id AND notification.issue_id = t.issue_id
      WHERE outcome_comment.workspace_id = w.id AND outcome_comment.issue_id = t.issue_id
        AND outcome_comment.author_type = 'agent'
        AND COALESCE(outcome_delivery.request_key, '') NOT LIKE 'task-watchdog:%'
        AND (
            outcome_comment.source_task_id = t.id
            OR (
                -- Share an existing wait with a follow-up that actually received
                -- the sender's output, including coalesced inputs. An unrelated
                -- task on the same issue cannot inherit this wait.
                COALESCE(notification.details->>'event', substring(outcome_delivery.request_key FROM '(?:^|:)(approval_required|human_required)(?::|$)')) IN ('approval_required', 'human_required')
                AND (
                    t.delegated_from_task_id = outcome_comment.source_task_id
                    OR EXISTS (
                        SELECT 1 FROM comment received
                        WHERE received.issue_id = t.issue_id AND received.source_task_id = outcome_comment.source_task_id
                          AND received.created_at >= outcome_comment.created_at
                          AND (received.id = t.trigger_comment_id OR received.id = ANY(t.delivered_comment_ids))
                    )
                )
                AND NOT EXISTS (
                    SELECT 1 FROM comment reply WHERE reply.issue_id = t.issue_id AND reply.author_type = 'member'
                      AND reply.type = 'comment' AND reply.created_at > outcome_comment.created_at
                )
            )
        )
        AND (
            (t.delegated_from_task_id IS NULL AND outcome_delivery.kind = 'conversation_reply')
            OR COALESCE(notification.details->>'event', substring(outcome_delivery.request_key FROM '(?:^|:)(approval_required|human_required|completed|failed|cancelled|canceled)(?::|$)'))
               IN ('approval_required', 'human_required', 'completed', 'failed', 'cancelled', 'canceled')
        )
  ))
), grouped AS (
    SELECT candidates.*,
           bool_or(already_alerted) OVER (PARTITION BY issue_id) AS issue_already_alerted,
           row_number() OVER (PARTITION BY issue_id ORDER BY completed_at DESC, task_id DESC) AS issue_rank
    FROM candidates
)
SELECT task_id, workspace_id, issue_id, agent_id, completed_at, issue_status,
       issue_title, issue_number, issue_prefix, workspace_slug, agent_name,
       detection_kind, comment_id, parent_comment_id, last_progress, last_progress_at
FROM grouped
WHERE issue_rank = 1 AND NOT issue_already_alerted
ORDER BY completed_at ASC, task_id ASC
LIMIT @candidate_limit;

-- name: LockWorkflowCheckSource :one
SELECT * FROM agent_task_queue WHERE id = @id FOR UPDATE;

-- name: ListFailedWorkflowChecks :many
SELECT t.id AS task_id, w.id AS workspace_id, t.issue_id, t.agent_id,
       t.completed_at, i.status AS issue_status, i.title AS issue_title,
       i.number AS issue_number, w.issue_prefix, w.slug AS workspace_slug,
       a.name AS agent_name, COALESCE(t.error, '')::text AS last_progress
FROM agent_task_queue t
JOIN issue i ON i.id = t.issue_id
JOIN workspace w ON w.id = i.workspace_id
JOIN agent a ON a.id = t.agent_id
JOIN agent_task_queue source ON source.id = t.trigger_evidence_ref_id
WHERE w.id = @workspace_id AND t.trigger_evidence_kind = 'workflow_check'
  AND t.status = 'failed' AND t.completed_at >= @completed_after AND t.completed_at <= @completed_before
  AND source.completed_at >= @completed_after
  AND issue_effective_status(w.id, i.status) NOT IN ('done', 'cancelled')
  AND NOT EXISTS (
      SELECT 1 FROM agent_task_queue stopped
      WHERE stopped.issue_id = t.issue_id AND stopped.status = 'cancelled'
        AND stopped.cancelled_by_type = 'member'
        AND NOT EXISTS (
            SELECT 1 FROM agent_task_queue resumed
            WHERE resumed.issue_id = t.issue_id AND resumed.created_at > stopped.completed_at
              AND resumed.originator_source = 'direct_human'
              AND resumed.trigger_evidence_kind IN ('comment', 'issue_assignment', 'rerun')
              AND resumed.retry_of_task_id IS NULL
        )
  )
  AND NOT EXISTS (SELECT 1 FROM agent_task_queue retry WHERE retry.retry_of_task_id = t.id)
  AND NOT EXISTS (SELECT 1 FROM agent_task_queue active WHERE active.issue_id = t.issue_id
      AND active.status IN ('queued', 'dispatched', 'running', 'waiting_local_directory', 'deferred'))
  AND NOT EXISTS (SELECT 1 FROM agent_task_queue newer WHERE newer.issue_id = t.issue_id
      AND newer.trigger_evidence_kind IS DISTINCT FROM 'workflow_check' AND newer.created_at > t.created_at)
  AND NOT EXISTS (SELECT 1 FROM channel_delivery d JOIN channel_delivery_message m ON m.delivery_id = d.id
      WHERE d.workspace_id = w.id AND d.issue_id = t.issue_id
        AND d.request_key = 'task-watchdog:silent-exit:' || t.id::text AND m.status = 'sent')
ORDER BY t.completed_at LIMIT @candidate_limit;

-- name: IsWorkflowCheckAllowed :one
-- User cancellation is a durable stop. Only a later direct human invocation
-- resumes recovery; autonomous handoffs and retries cannot clear that boundary.
SELECT EXISTS (
    SELECT 1 FROM issue i
    JOIN agent a ON a.workspace_id = i.workspace_id AND a.id = @agent_id
    JOIN agent_task_queue source ON source.issue_id = i.id AND source.agent_id = a.id
    WHERE i.id = @issue_id AND source.id = @source_task_id
      AND source.status = 'completed' AND source.completed_at >= @completed_after
      AND source.trigger_evidence_kind IS DISTINCT FROM 'workflow_check'
      AND issue_effective_status(i.workspace_id, i.status) NOT IN ('done', 'cancelled')
      AND NOT EXISTS (
          SELECT 1 FROM agent_task_queue active
          WHERE active.issue_id = i.id
            AND active.id IS DISTINCT FROM sqlc.narg('check_task_id')::uuid
            AND active.status IN ('queued', 'dispatched', 'running', 'waiting_local_directory', 'deferred')
      )
      AND NOT EXISTS (
          SELECT 1 FROM agent_task_queue newer
          WHERE newer.issue_id = i.id AND newer.status = 'completed'
            AND newer.trigger_evidence_kind IS DISTINCT FROM 'workflow_check'
            AND newer.completed_at > source.completed_at
      )
      AND NOT EXISTS (
          SELECT 1 FROM agent_task_queue stopped
          WHERE stopped.issue_id = i.id AND stopped.status = 'cancelled'
            AND stopped.cancelled_by_type = 'member'
            AND NOT EXISTS (
                SELECT 1 FROM agent_task_queue resumed
                WHERE resumed.issue_id = i.id AND resumed.created_at > stopped.completed_at
                  AND resumed.originator_source = 'direct_human'
                  AND resumed.trigger_evidence_kind IN ('comment', 'issue_assignment', 'rerun')
                  AND resumed.retry_of_task_id IS NULL
            )
      )
) AS allowed;

-- name: CancelWorkflowChecksForIssue :many
UPDATE agent_task_queue
SET status = 'cancelled', completed_at = now(), prepare_lease_expires_at = NULL,
    cancelled_by_type = 'system', cancelled_by_id = NULL, cancelled_by_name = NULL
WHERE issue_id = @issue_id AND trigger_evidence_kind = 'workflow_check'
  AND status IN ('queued', 'dispatched', 'running', 'waiting_local_directory', 'deferred')
RETURNING *;
