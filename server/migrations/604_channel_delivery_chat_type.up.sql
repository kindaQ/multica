-- The conversation type a delivery belongs to ('p2p' / 'group'). Topic
-- threading is scoped to direct chats, and several delivery paths (comment
-- receipts, terminal notices, live-input acks) run without a binding in hand
-- — the delivery row is the only place that still knows which kind of
-- conversation it is addressing.
ALTER TABLE channel_delivery
    ADD COLUMN chat_type TEXT;
