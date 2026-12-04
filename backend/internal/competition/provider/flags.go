package provider

import "context"

// FlagSubmitter is implemented by adapters that can submit flags (CTFd with
// an account). It is optional: callers type-assert the CompetitionProvider.
//
// SubmitFlag sends value for the challenge once and never retries the
// submission itself (a repeated attempt could count twice at the provider);
// it may retry what precedes it (a login, fetching a CSRF nonce). A verdict
// is a SubmitResult; everything else (rate limiting, a paused CTF, an
// attempt refused without judging the value, network and credential
// failures) is an *Error.
type FlagSubmitter interface {
	SubmitFlag(ctx context.Context, externalID, value string) (SubmitResult, error)
}

// SubmitStatus is the provider's verdict on a submitted flag.
type SubmitStatus string

const (
	SubmitCorrect   SubmitStatus = "correct"
	SubmitIncorrect SubmitStatus = "incorrect"
	// SubmitAlreadySolved: the team had already solved the challenge (the
	// value itself was not judged).
	SubmitAlreadySolved SubmitStatus = "already_solved"
)

// SubmitResult is a verdict. Message is the provider's own text (e.g. CTFd's
// data.message); callers reduce it to one short line before showing it.
type SubmitResult struct {
	Status  SubmitStatus
	Message string
}
