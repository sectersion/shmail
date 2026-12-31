-- 0006_spam_feedback: count labeled examples per user so the classifier only
-- activates after enough real feedback, regardless of message length.

CREATE TABLE spam_feedback (
    user_id       INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    spam_examples INTEGER NOT NULL DEFAULT 0,
    ham_examples  INTEGER NOT NULL DEFAULT 0
);
