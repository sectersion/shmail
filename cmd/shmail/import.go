package main

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/sectersion/shmail/internal/mbox"
	"github.com/sectersion/shmail/internal/store"
)

type importMessageResult struct {
	MessageID string `json:"message_id,omitempty"`
	ThreadID  string `json:"thread_id,omitempty"`
	Subject   string `json:"subject,omitempty"`
	From      string `json:"from,omitempty"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

type importResult struct {
	Imported   int                   `json:"imported"`
	Duplicates int                   `json:"duplicates"`
	Failed     int                   `json:"failed"`
	Messages   []importMessageResult `json:"messages"`
}

func importResendID(userID int64, msg mbox.Message) string {
	key := msg.MessageID
	if key == "" {
		key = "hash:" + msg.RawHash
	}
	return fmt.Sprintf("mbox:%d:%s", userID, key)
}

func runImportCommand(w io.Writer, b inboxBackend, args []string, stdin io.Reader) error {
	jsonOut, rest := takeJSONFlag(args)
	if len(rest) > 0 {
		return errors.New("usage: import [--json] < inbox.mbox")
	}
	parsed, err := mbox.Parse(stdin)
	if err != nil {
		return fmt.Errorf("import: %w", err)
	}
	out := importResult{Messages: make([]importMessageResult, 0, len(parsed.Messages)+len(parsed.Skipped))}
	for _, skip := range parsed.Skipped {
		out.Failed++
		out.Messages = append(out.Messages, importMessageResult{
			Status: "failed",
			Error:  fmt.Sprintf("message %d: %s", skip.Index, skip.Reason),
		})
	}
	for _, msg := range parsed.Messages {
		receivedAt := msg.Date
		if receivedAt.IsZero() {
			receivedAt = time.Now().UTC()
		}
		res := importMessageResult{
			MessageID: msg.MessageID,
			Subject:   msg.Subject,
			From:      msg.FromAddr,
			Status:    "imported",
		}
		if msg.MessageID != "" {
			has, err := b.st.HasMessageID(b.user.ID, msg.MessageID)
			if err != nil {
				return fmt.Errorf("import: %w", err)
			}
			if has {
				res.Status = "duplicate"
				out.Duplicates++
				out.Messages = append(out.Messages, res)
				continue
			}
		}
		_, th, err := b.st.InsertInbound(store.InboundRequest{
			UserID:          b.user.ID,
			ResendID:        importResendID(b.user.ID, msg),
			MessageIDHeader: msg.MessageID,
			InReplyTo:       msg.InReplyTo,
			Refs:            msg.References,
			FromName:        msg.FromName,
			FromAddr:        msg.FromAddr,
			ToAddrs:         msg.To,
			CCAddrs:         msg.CC,
			BCCAddrs:        msg.BCC,
			Subject:         msg.Subject,
			BodyText:        msg.BodyText,
			BodyHTML:        msg.BodyHTML,
			ReceivedAt:      receivedAt,
		})
		if err != nil {
			if errors.Is(err, store.ErrDuplicateMessage) {
				res.Status = "duplicate"
				out.Duplicates++
			} else {
				res.Status = "failed"
				res.Error = err.Error()
				out.Failed++
			}
			out.Messages = append(out.Messages, res)
			continue
		}
		res.ThreadID = strconv.FormatInt(th.ID, 10)
		out.Imported++
		out.Messages = append(out.Messages, res)
	}
	if jsonOut {
		return writeJSON(w, out)
	}
	for _, r := range out.Messages {
		switch r.Status {
		case "imported":
			if _, err := fmt.Fprintf(w, "imported\t%s\t%s\t%s\n", r.ThreadID, r.MessageID, r.Subject); err != nil {
				return err
			}
		case "duplicate":
			if _, err := fmt.Fprintf(w, "duplicate\t%s\t%s\n", r.MessageID, r.Subject); err != nil {
				return err
			}
		default:
			if _, err := fmt.Fprintf(w, "failed\t%s\t%s\n", r.MessageID, r.Error); err != nil {
				return err
			}
		}
	}
	_, err = fmt.Fprintf(w, "imported %d, duplicates %d, failed %d\n", out.Imported, out.Duplicates, out.Failed)
	return err
}
