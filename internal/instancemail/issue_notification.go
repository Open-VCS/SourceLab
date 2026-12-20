package instancemail

import (
	"context"
	"errors"
	"net/textproto"
	"net/url"

	"github.com/google/uuid"
)

// DeliveryOutcome is safe to expose in aggregate diagnostics. SMTP reply
// text, recipients and connection details never leave the transport.
type DeliveryOutcome uint8

const (
	Accepted DeliveryOutcome = iota
	Temporary
	Permanent
	Indeterminate
	Abandoned
)

type deliveryError struct {
	error
	outcome DeliveryOutcome
}

func (e deliveryError) Unwrap() error { return e.error }

func relayError(category, reply error, final bool) error {
	var status *textproto.Error
	if errors.As(reply, &status) {
		switch {
		case status.Code >= 400 && status.Code <= 499:
			return deliveryError{category, Temporary}
		case status.Code >= 500 && status.Code <= 599:
			return deliveryError{category, Permanent}
		}
	}
	if final {
		// The message terminator may already have reached the relay.
		return deliveryError{category, Indeterminate}
	}
	return deliveryError{category, Temporary}
}

type deliveryFence struct {
	messageID string
	commit    func() bool
}

// SendWatchedIssue has no caller-supplied message content. Only the configured
// same-instance inbox is linked. commit persists the ambiguity fence just
// before DATA acceptance; false aborts without finishing the message.
func SendWatchedIssue(ctx context.Context, settings Settings, recipient, publicOrigin, id string, commit func() bool) DeliveryOutcome {
	opaqueID, err := uuid.Parse(id)
	base, originErr := url.Parse(publicOrigin)
	if err != nil || opaqueID.String() != id || originErr != nil || base.Host == "" || base.User != nil ||
		(base.Scheme != "http" && base.Scheme != "https") || base.RawQuery != "" || base.Fragment != "" || commit == nil {
		return Permanent
	}
	inbox := base.JoinPath("dashboard", "notifications")
	err = sendMessage(ctx, settings, recipient, "New activity in your SourceLab inbox",
		"There is new activity in a SourceLab repository you watch. Sign in to view it:\r\n\r\n"+inbox.String()+
			"\r\n\r\nYou can change email delivery in SourceLab Preferences.\r\n", &deliveryFence{
			messageID: opaqueID.String() + "@notifications.sourcelab.invalid",
			commit:    commit,
		})
	if err == nil {
		return Accepted
	}
	var classified deliveryError
	if errors.As(err, &classified) {
		return classified.outcome
	}
	return Permanent
}
