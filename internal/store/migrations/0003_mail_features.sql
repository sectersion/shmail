-- 0003_mail_features: BCC recipients, Resend delivery status, and per-user
-- blocked senders.

ALTER TABLE messages ADD COLUMN bcc_addrs TEXT NOT NULL DEFAULT '[]';
ALTER TABLE messages ADD COLUMN delivery_status TEXT NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN delivery_error TEXT NOT NULL DEFAULT '';

CREATE TABLE blocked_senders (
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    addr       TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, addr)
);
