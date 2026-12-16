# Feishu Bot sharing

- `server/internal/integrations/lark/registration_service.go`: completes registration, squad association and installer binding in one transaction.
- `server/internal/integrations/lark/registration_target.go`: resolves the existing squad from its leader, checks management permission and preserves existing Bot associations.
- `server/pkg/db/queries/channel.sql`: discovers the shared Bot for the squad leader and members.
- `packages/views/settings/components/lark-tab.tsx`: displays the server's binding result and starts explicit agent or squad registration.
- `server/internal/integrations/lark/registration_target_test.go`: verifies registration, immediate member discovery, reauthorization and rollback.

- `server/internal/handler/squad.go` and `squad_lark.go`: associate an existing personal Bot during squad creation or leader changes and publish the association after commit.
- `server/internal/handler/squad_lark_test.go`: verifies both operation orders, immediate member access, ownership permissions and preserved bindings.

## Guest pairing

- `server/cmd/multica/cmd_feishu_pairing.go`: owner CLI commands for listing, approving and revoking access.
- `server/internal/handler/lark_pairing.go`: authenticated owner checks, code approval, revocation and requester confirmation.
- `server/internal/integrations/lark/pairing.go` and `server/pkg/db/queries/feishu_pairing.sql`: per-bot user grants, expiring codes and prompt throttling.
- `server/internal/integrations/lark/admission.go`, `feishu_resolvers.go` and `route_resolver.go`: addressed-message filtering before authentication, owner-sponsored execution and routing quoted Issue notifications by the sent message ID within the installation and workspace.
- `server/internal/integrations/lark/pairing_test.go` and `server/internal/handler/lark_pairing_test.go`: guest access, owner-only approval, expiration, revocation, repeated requests and group-message filtering.

## Issue replies

- `ws_frame_decoder.go` and `admission.go`: accept direct messages without a mention and require an explicit bot mention in groups and group topics before routing.

- `issue_ingester.go`, `delivery_service.go`, and `GetFeishuIssueOriginGroup` in `channel.sql`: route replies and notifications to the issue creation group.

- `server/internal/integrations/lark/internal_comment.go`: identifies internal `/note` comments and agent/squad handoffs using the same command and mention boundaries as Issue routing.
- `server/internal/integrations/lark/outbound.go` and `delivery_service.go`: exclude internal comments and their attachments from automatic forwarding and explicit comment supplements.
- `server/internal/handler/lark.go`: returns a specific error for internal-comment supplements, directing the caller to send a separate user-facing notification.
- `server/internal/integrations/lark/outbound_test.go`: verifies notes and handoffs remain local while ordinary replies, member mentions and Issue references are delivered.
- `inbound_enricher.go` and `media_ingest.go` in `server/internal/integrations/lark/` use the explicitly quoted message to download its file. The channel media binder attaches it to the invoking Chat message or Issue comment before task execution.
- `server/internal/integrations/lark/outbound_attachments.go`: combines supported images with the comment in a rich-text post, sends files into its topic, and associates every message with the original comment.
- `server/internal/integrations/lark/http_media.go`: uploads image/file resources using the destination Bot and sends file messages.
- `server/internal/integrations/lark/outbound_attachments_test.go` and `http_media_test.go`: verify mixed attachments, partial retries, quoted-file routing, multipart uploads and authentication refresh.
- `server/pkg/db/queries/channel.sql`: distinguishes proactive notifications from automatic comment parts so partial retries skip only successful parts.

- `server/internal/integrations/lark/proactive_attachments.go`: saves proactive post images from the sent message on their Issue comment and checks all message parts before treating retries as complete.
- `server/internal/handler/lark_comment_notification_test.go`: verifies internal-comment rejection, proactive image persistence, supplements with images/files, concurrent deduplication, and partial-send recovery.

- `inbound_enricher.go` and `issue_discussion.go` collect the reference messages for an addressed Issue turn. `GetLatestFeishuTopicQuestion` in `channel.sql` identifies the delivered clarification. The claim handler in `daemon.go` includes the discussion as reference material in the task input.
