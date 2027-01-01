package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/resend"
	"github.com/sectersion/shmail/internal/store"
)

const (
	outboundLease        = 90 * time.Second
	outboundBaseBackoff  = 30 * time.Second
	outboundMaxBackoff   = 30 * time.Minute
	outboundMaxAttempts  = 6
	outboundPollInterval = 5 * time.Second
	outboundBatchSize    = 10
)

// outboundPolicy tunes retries and leases for delivery attempts.
type outboundPolicy struct {
	Lease       time.Duration
	BaseBackoff time.Duration
	MaxBackoff  time.Duration
	MaxAttempts int
}

func defaultOutboundPolicy() outboundPolicy {
	return outboundPolicy{
		Lease:       outboundLease,
		BaseBackoff: outboundBaseBackoff,
		MaxBackoff:  outboundMaxBackoff,
		MaxAttempts: outboundMaxAttempts,
	}
}

// outboundBackoff returns the delay before attempt+1 after attempt failed.
func outboundBackoff(policy outboundPolicy, attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if policy.BaseBackoff <= 0 {
		policy.BaseBackoff = outboundBaseBackoff
	}
	if policy.MaxBackoff <= 0 || policy.MaxBackoff < policy.BaseBackoff {
		policy.MaxBackoff = outboundMaxBackoff
		if policy.MaxBackoff < policy.BaseBackoff {
			policy.MaxBackoff = policy.BaseBackoff
		}
	}
	d := policy.BaseBackoff
	for i := 1; i < attempt; i++ {
		if d >= policy.MaxBackoff/2 {
			return policy.MaxBackoff
		}
		d *= 2
	}
	if d > policy.MaxBackoff {
		d = policy.MaxBackoff
	}
	return d
}

// outboundDelivery sends stored messages through Resend and records the result.
// Transient failures stay queued with exponential backoff; terminal failures
// become failed rows that the user can retry manually.
type outboundDelivery struct {
	st     *store.Store
	mailer *resend.Client
	policy outboundPolicy
	logger *slog.Logger
}

func (d outboundDelivery) loggerOrDefault() *slog.Logger {
	if d.logger != nil {
		return d.logger
	}
	return slog.Default()
}

func (d outboundDelivery) policyOrDefault() outboundPolicy {
	p := d.policy
	def := defaultOutboundPolicy()
	if p.Lease <= 0 {
		p.Lease = def.Lease
	}
	if p.BaseBackoff <= 0 {
		p.BaseBackoff = def.BaseBackoff
	}
	if p.MaxBackoff <= 0 {
		p.MaxBackoff = def.MaxBackoff
	}
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = def.MaxAttempts
	}
	return p
}

// deliver makes one delivery attempt for msg, which must already be leased via
// StartOutboundAttempt or ClaimDueOutbound. It returns queued=true when a
// transient failure was scheduled for background retry, and a non-nil error
// only when the message reached a terminal failed state.
func (d outboundDelivery) deliver(ctx context.Context, msg store.Message, now time.Time) (queued bool, err error) {
	policy := d.policyOrDefault()
	key := msg.IdempotencyKey
	if key == "" {
		key = fmt.Sprintf("shmail-msg-%d", msg.ID)
	}
	payload := resend.SendRequest{
		From:           mail.FormatAddress(msg.FromName, msg.FromAddr),
		To:             msg.ToAddrs,
		CC:             msg.CCAddrs,
		BCC:            msg.BCCAddrs,
		Subject:        msg.Subject,
		Text:           msg.BodyText,
		IdempotencyKey: key,
	}
	if msg.InReplyTo != "" || msg.Refs != "" {
		payload.Headers = map[string]string{}
		if msg.InReplyTo != "" {
			payload.Headers["In-Reply-To"] = msg.InReplyTo
		}
		if msg.Refs != "" {
			payload.Headers["References"] = msg.Refs
		}
	}
	res, err := d.mailer.Send(ctx, payload)
	if err != nil {
		friendly := friendlySendErr(err)
		logger := d.loggerOrDefault()
		if resend.IsRetryable(err) && msg.Attempts < policy.MaxAttempts {
			next := now.Add(outboundBackoff(policy, msg.Attempts))
			if serr := d.st.ScheduleOutboundRetry(msg.ID, next, friendly.Error()); serr != nil {
				logger.Error("schedule outbound retry", "message_id", msg.ID, "err", serr)
				return false, friendly
			}
			logger.Warn("outbound send failed; queued for retry",
				"message_id", msg.ID, "attempt", msg.Attempts, "next_attempt", next.UTC().Format(time.RFC3339), "err", friendly)
			return true, nil
		}
		errorText := friendly.Error()
		if resend.IsRetryable(err) && msg.Attempts >= policy.MaxAttempts {
			errorText = fmt.Sprintf("%s (gave up after %d attempts)", errorText, msg.Attempts)
		}
		if uerr := d.st.UpdateOutbound(msg.ID, "failed", "", "", errorText); uerr != nil {
			logger.Error("record failed outbound", "message_id", msg.ID, "err", uerr)
		}
		return false, errors.New(errorText)
	}
	messageID := res.MessageID
	if messageID == "" && res.ID != "" {
		messageID = lookupResendMessageID(ctx, d.mailer, res.ID)
	}
	if uerr := d.st.UpdateOutbound(msg.ID, "sent", res.ID, messageID, ""); uerr != nil {
		d.loggerOrDefault().Error("record sent outbound", "message_id", msg.ID, "resend_id", res.ID, "err", uerr)
	} else if !msg.ScheduledAt.IsZero() {
		if serr := d.st.MarkScheduledSent(msg.ID, msg.ThreadID, now); serr != nil {
			d.loggerOrDefault().Error("finalize scheduled outbound", "message_id", msg.ID, "err", serr)
		}
	}
	return false, nil
}

// lookupResendMessageID asks Resend for the RFC Message-ID it assigned. The
// send response only carries the email id and the Message-ID can take a moment
// to appear, so a few short retries keep replies threaded by header.
func lookupResendMessageID(ctx context.Context, mailer *resend.Client, resendID string) string {
	for attempt := 0; attempt < 5; attempt++ {
		mid, err := mailer.MessageID(ctx, resendID)
		if err == nil && mid != "" {
			return mid
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(200 * time.Millisecond):
		}
	}
	slog.Default().Warn("resend message id not available after send", "resend_id", resendID)
	return ""
}

// outboundWorker drains queued outbound messages in the background, retrying
// transient failures with exponential backoff and recovering leases left behind
// by a crashed process.
type outboundWorker struct {
	delivery     outboundDelivery
	pollInterval time.Duration
	now          func() time.Time
	wake         chan struct{}
	logger       *slog.Logger
}

func newOutboundWorker(st *store.Store, mailer *resend.Client, logger *slog.Logger) *outboundWorker {
	if logger == nil {
		logger = slog.Default()
	}
	return &outboundWorker{
		delivery: outboundDelivery{
			st:     st,
			mailer: mailer,
			policy: defaultOutboundPolicy(),
			logger: logger,
		},
		pollInterval: outboundPollInterval,
		now:          time.Now,
		wake:         make(chan struct{}, 1),
		logger:       logger,
	}
}

// Run drains due queued mail immediately, then on a ticker or wake signal
// until ctx is canceled.
func (w *outboundWorker) Run(ctx context.Context) {
	interval := w.pollInterval
	if interval <= 0 {
		interval = outboundPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	w.drain(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.drain(ctx)
		case <-w.wake:
			w.drain(ctx)
		}
	}
}

// wakeWorker nudges Run to check the queue soon without blocking.
func (w *outboundWorker) wakeWorker() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// drain processes due batches until fewer than a full batch is claimed or ctx
// is canceled.
func (w *outboundWorker) drain(ctx context.Context) {
	for {
		n, err := w.runOnce(ctx, w.now())
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				w.logger.Error("drain outbound queue", "err", err)
			}
			return
		}
		if n < outboundBatchSize || ctx.Err() != nil {
			return
		}
	}
}

// runOnce claims and attempts every due message at now, returning how many
// were processed.
func (w *outboundWorker) runOnce(ctx context.Context, now time.Time) (int, error) {
	policy := w.delivery.policyOrDefault()
	msgs, err := w.delivery.st.ClaimDueOutbound(now, policy.Lease, outboundBatchSize)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, m := range msgs {
		if err := ctx.Err(); err != nil {
			return processed, err
		}
		processed++
		if _, err := w.delivery.deliver(ctx, m, now); err != nil {
			w.logger.Warn("outbound delivery failed", "message_id", m.ID, "attempt", m.Attempts, "err", err)
		}
	}
	return processed, nil
}

// deliverer builds the delivery helper for the signed-in backend.
func (b inboxBackend) deliverer() outboundDelivery {
	return outboundDelivery{
		st:     b.st,
		mailer: b.mailer,
		policy: defaultOutboundPolicy(),
		logger: slog.Default(),
	}
}

// attemptDelivery leases a queued message and makes the interactive first
// delivery attempt. A transient failure leaves it queued with backoff.
func (b inboxBackend) attemptDelivery(msg store.Message, now time.Time) (bool, error) {
	policy := defaultOutboundPolicy()
	leased, err := b.st.StartOutboundAttempt(msg.ID, now, policy.Lease)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, errors.New("that message is already being sent — try :refresh")
		}
		return false, errors.New("couldn't start sending — try again")
	}
	return b.deliverer().deliver(context.Background(), leased, now)
}
