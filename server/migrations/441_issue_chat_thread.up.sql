-- One Feishu topic (话题) per (issue, chat) so every reply about the same issue
-- lands in the same thread instead of flooding the p2p main window. The topic is
-- anchored on the user message that triggered the first reply; later replies
-- target that same root, which Feishu keeps inside the existing topic.
--
-- chat_id is part of the key on purpose: a workspace has many members, each with
-- their own direct chat with the bot, and an anchor row from one member's chat
-- can never anchor a reply in another member's chat.
--
-- workspace_id is carried explicitly (no foreign keys) so workspace teardown
-- can prune this table through DeleteWorkspaceLeafData, and issue teardown
-- through DeleteChannelRoutingDataByIssue.
CREATE TABLE issue_chat_thread (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    UUID NOT NULL,
    installation_id UUID NOT NULL,
    issue_id        UUID NOT NULL,
    chat_id         TEXT NOT NULL,
    root_message_id TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
