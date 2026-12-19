package ui

// Result is the outcome of one check or step. Its value is the word that
// `ck doctor --json` prints, so the words must not change. It lives here, the
// lowest package that doctor, shellinit, and job all import.
type Result string

// The three outcomes of a check.
const (
	ResultOK   Result = "ok"
	ResultWarn Result = "warn"
	ResultFail Result = "fail"
)
