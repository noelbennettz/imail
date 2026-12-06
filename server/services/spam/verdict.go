package spam

// Reason codes are stable machine keys, not sentences: the webmail translates
// them, so the explanation follows the interface language instead of the
// language the server happened to be built in.
const (
	ReasonBlockedSender       = "blocked_sender"
	ReasonSpoofedLocalDomain  = "spoofed_local_domain"
	ReasonDMARCRejectBothFail = "dmarc_reject_both_failed"
	ReasonDMARCQuarantineBoth = "dmarc_quarantine_both_failed"
	ReasonSPFFailedNoDKIM     = "spf_failed_no_dkim"
	ReasonDMARCPolicyNoSignal = "dmarc_policy_without_failure"
)

// SenderRule is the mailbox owner's own judgement about a sender.
type SenderRule int

const (
	// SenderNeutral means the owner has said nothing about this sender.
	SenderNeutral SenderRule = iota
	SenderAllowedByUser
	SenderBlockedByUser
)

// Input is everything the verdict is computed from. No network access happens
// here: the caller resolves the DMARC policy once per message.
type Input struct {
	FromDomain         string
	SPFPassed          bool
	DKIMPassed         bool
	Policy             DMARCPolicy
	SpoofedLocalDomain bool
	SenderRule         SenderRule
}

// Verdict is what the caller stores and shows.
type Verdict struct {
	Junk   bool
	Score  int
	Reason string
}

// Evaluate applies the signals in order of authority: the owner's own allow or
// block entry outranks anything the server measured, because a person who says
// "this is not spam" knows more than SPF does.
func Evaluate(in Input) Verdict {
	switch in.SenderRule {
	case SenderBlockedByUser:
		return Verdict{Junk: true, Score: 2, Reason: ReasonBlockedSender}
	case SenderAllowedByUser:
		return Verdict{Junk: false, Score: 0, Reason: ""}
	}

	if in.SpoofedLocalDomain && !in.SPFPassed {
		return Verdict{Junk: true, Score: 2, Reason: ReasonSpoofedLocalDomain}
	}

	bothFailed := !in.SPFPassed && !in.DKIMPassed
	switch in.Policy {
	case PolicyReject, PolicyQuarantine:
		if bothFailed {
			reason := ReasonDMARCRejectBothFail
			if in.Policy == PolicyQuarantine {
				reason = ReasonDMARCQuarantineBoth
			}
			return Verdict{Junk: true, Score: 2, Reason: reason}
		}
		if !in.SPFPassed || !in.DKIMPassed {
			// The domain asked for filtering and one check failed. Without
			// proper alignment computation a single pass is enough to keep the
			// message, but the score records the doubt.
			return Verdict{Junk: false, Score: 1, Reason: ReasonDMARCPolicyNoSignal}
		}
		return Verdict{Junk: false, Score: 0, Reason: ""}
	}

	if bothFailed {
		// The domain publishes no policy, so its mail is not moved, but the
		// failure is recorded and shown.
		return Verdict{Junk: false, Score: 1, Reason: ReasonSPFFailedNoDKIM}
	}
	return Verdict{Junk: false, Score: 0, Reason: ""}
}
