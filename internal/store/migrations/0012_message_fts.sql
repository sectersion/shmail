-- 0012_message_fts: full-text search over messages via FTS5.
-- External-content table keyed by messages.id; triggers keep it in sync.

CREATE VIRTUAL TABLE message_fts USING fts5(
    body_text,
    subject,
    from_name,
    from_addr,
    to_addrs,
    cc_addrs,
    bcc_addrs,
    content='messages',
    content_rowid='id',
    tokenize='unicode61 remove_diacritics 2'
);

INSERT INTO message_fts(rowid, body_text, subject, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs)
SELECT id, body_text, subject, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs FROM messages;

CREATE TRIGGER messages_fts_ai AFTER INSERT ON messages BEGIN
    INSERT INTO message_fts(rowid, body_text, subject, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs)
    VALUES (new.id, new.body_text, new.subject, new.from_name, new.from_addr, new.to_addrs, new.cc_addrs, new.bcc_addrs);
END;

CREATE TRIGGER messages_fts_ad AFTER DELETE ON messages BEGIN
    INSERT INTO message_fts(message_fts, rowid, body_text, subject, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs)
    VALUES ('delete', old.id, old.body_text, old.subject, old.from_name, old.from_addr, old.to_addrs, old.cc_addrs, old.bcc_addrs);
END;

CREATE TRIGGER messages_fts_au AFTER UPDATE ON messages BEGIN
    INSERT INTO message_fts(message_fts, rowid, body_text, subject, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs)
    VALUES ('delete', old.id, old.body_text, old.subject, old.from_name, old.from_addr, old.to_addrs, old.cc_addrs, old.bcc_addrs);
    INSERT INTO message_fts(rowid, body_text, subject, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs)
    VALUES (new.id, new.body_text, new.subject, new.from_name, new.from_addr, new.to_addrs, new.cc_addrs, new.bcc_addrs);
END;
