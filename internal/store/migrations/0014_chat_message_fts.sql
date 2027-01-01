-- 0014_chat_message_fts: full-text search over chat message bodies.
-- External-content FTS5 table keyed by chat_messages.id; triggers keep it in sync.

CREATE VIRTUAL TABLE chat_message_fts USING fts5(
    body,
    content='chat_messages',
    content_rowid='id',
    tokenize='unicode61 remove_diacritics 2'
);

INSERT INTO chat_message_fts(rowid, body)
SELECT id, body FROM chat_messages;

CREATE TRIGGER chat_messages_fts_ai AFTER INSERT ON chat_messages BEGIN
    INSERT INTO chat_message_fts(rowid, body) VALUES (new.id, new.body);
END;

CREATE TRIGGER chat_messages_fts_ad AFTER DELETE ON chat_messages BEGIN
    INSERT INTO chat_message_fts(chat_message_fts, rowid, body) VALUES ('delete', old.id, old.body);
END;

CREATE TRIGGER chat_messages_fts_au AFTER UPDATE ON chat_messages BEGIN
    INSERT INTO chat_message_fts(chat_message_fts, rowid, body) VALUES ('delete', old.id, old.body);
    INSERT INTO chat_message_fts(rowid, body) VALUES (new.id, new.body);
END;
