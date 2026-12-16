-- name: RequestFeishuPairing :one
INSERT INTO feishu_pairing (workspace_id, installation_id, app_id, channel_user_id, owner_user_id, code)
SELECT i.workspace_id, i.id, i.config->>'app_id', sqlc.arg(channel_user_id), i.installer_user_id, sqlc.arg(code)
FROM channel_installation i
WHERE i.id = sqlc.arg(installation_id) AND i.workspace_id = sqlc.arg(workspace_id)
  AND EXISTS (SELECT 1 FROM member m WHERE m.workspace_id=i.workspace_id AND m.user_id=i.installer_user_id)
  AND i.channel_type = 'feishu' AND i.status = 'active'
ON CONFLICT (installation_id, channel_user_id) DO UPDATE SET
    owner_user_id = EXCLUDED.owner_user_id, app_id = EXCLUDED.app_id,
    code = EXCLUDED.code, status = 'pending', expires_at = now() + INTERVAL '1 hour',
    prompted_at = NULL, prompted_in = NULL, approved_at = NULL, created_at = now()
WHERE feishu_pairing.app_id <> EXCLUDED.app_id
   OR feishu_pairing.owner_user_id <> EXCLUDED.owner_user_id
   OR (feishu_pairing.status <> 'approved' AND feishu_pairing.expires_at <= now())
RETURNING *;

-- name: GetFeishuPairing :one
SELECT p.* FROM feishu_pairing p
JOIN channel_installation i ON i.id=p.installation_id AND i.workspace_id=p.workspace_id
WHERE p.installation_id=$1 AND p.channel_user_id=$2 AND p.workspace_id=$3
 AND p.app_id=i.config->>'app_id' AND p.owner_user_id=i.installer_user_id AND i.status='active';

-- name: ClaimFeishuPairingPrompt :one
UPDATE feishu_pairing SET prompted_at = now(), prompted_in = sqlc.arg(prompted_in)
WHERE id = sqlc.arg(id) AND status = 'pending' AND expires_at > now()
  AND (prompted_at IS NULL OR prompted_at < now() - INTERVAL '1 hour'
       OR (prompted_in = 'group' AND sqlc.arg(prompted_in) = 'p2p'))
RETURNING *;

-- name: ReleaseFeishuPairingPrompt :exec
UPDATE feishu_pairing SET prompted_at = NULL WHERE id = $1 AND prompted_at = $2 AND status = 'pending';

-- name: ListOwnedFeishuPairings :many
SELECT p.* FROM feishu_pairing p
JOIN channel_installation i ON i.id = p.installation_id AND i.workspace_id = p.workspace_id
WHERE EXISTS (SELECT 1 FROM member m WHERE m.workspace_id=i.workspace_id AND m.user_id=i.installer_user_id)
  AND i.channel_type = 'feishu' AND i.status = 'active' AND p.app_id=i.config->>'app_id'
  AND i.installer_user_id = $1 AND p.owner_user_id = $1
  AND (p.status = 'approved' OR (p.status = 'pending' AND p.expires_at > now()))
ORDER BY p.created_at DESC;

-- name: ApproveFeishuPairing :one
UPDATE feishu_pairing p SET status = 'approved', approved_at = COALESCE(p.approved_at, now())
FROM channel_installation i
WHERE p.code = $1 AND p.owner_user_id = $2 AND i.installer_user_id = $2
  AND i.id = p.installation_id AND i.workspace_id = p.workspace_id AND p.app_id=i.config->>'app_id'
  AND EXISTS (SELECT 1 FROM member m WHERE m.workspace_id=i.workspace_id AND m.user_id=i.installer_user_id)
  AND i.channel_type = 'feishu' AND i.status = 'active'
  AND p.status = 'pending' AND p.expires_at > now()
RETURNING p.*;

-- name: RevokeFeishuPairing :one
UPDATE feishu_pairing p SET status = 'revoked', expires_at = now() + INTERVAL '1 hour'
FROM channel_installation i
WHERE p.id = $1 AND p.owner_user_id = $2 AND i.installer_user_id = $2
  AND i.id = p.installation_id AND i.workspace_id = p.workspace_id AND p.app_id=i.config->>'app_id'
  AND EXISTS (SELECT 1 FROM member m WHERE m.workspace_id=i.workspace_id AND m.user_id=i.installer_user_id)
  AND i.channel_type = 'feishu'
RETURNING p.*;

-- name: DeleteFeishuPairingsByInstallation :exec
DELETE FROM feishu_pairing WHERE installation_id = $1;

-- name: GetOwnedFeishuPairingByCode :one
SELECT p.* FROM feishu_pairing p
JOIN channel_installation i ON i.id = p.installation_id AND i.workspace_id = p.workspace_id
WHERE p.code = $1 AND p.owner_user_id = $2 AND i.installer_user_id = $2 AND p.app_id=i.config->>'app_id'
  AND EXISTS (SELECT 1 FROM member m WHERE m.workspace_id=i.workspace_id AND m.user_id=i.installer_user_id)
  AND i.channel_type = 'feishu' AND i.status = 'active';
