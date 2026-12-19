package ui

import "testing"

var sampleRows = []Row{
	{Result: ResultOK, Name: "key pair", Detail: "kept ~/.ssh/cloudkit/web"},
	{Result: ResultWarn, Name: "Include", Detail: "not added"},
	{Result: ResultFail, Name: "doctor"},
}

// With no color, Rows writes the plain list: the result word, the name, and
// the detail, in aligned columns. A script can read it.
func TestRowsPlainList(t *testing.T) {
	t.Parallel()
	u, out, _ := styledUI(false, false)
	if err := u.Rows(u.Out, sampleRows); err != nil {
		t.Fatal(err)
	}
	want := "ok    key pair  kept ~/.ssh/cloudkit/web\n" +
		"warn  Include   not added\n" +
		"fail  doctor\n"
	if out.String() != want {
		t.Errorf("plain rows =\n%q\nwant\n%q", out.String(), want)
	}
}

// With color on stdout and no rail, Rows writes the plain list too, because
// the rail marks need an open rail.
func TestRowsWithColorAndNoRailAreThePlainList(t *testing.T) {
	t.Parallel()
	u, out, _ := styledUI(true, false)
	if err := u.Rows(u.Out, sampleRows); err != nil {
		t.Fatal(err)
	}
	want := "ok    key pair  kept ~/.ssh/cloudkit/web\n" +
		"warn  Include   not added\n" +
		"fail  doctor\n"
	if out.String() != want {
		t.Errorf("rows =\n%q\nwant\n%q", out.String(), want)
	}
}

func TestRowsWithJSONHaveNoCodes(t *testing.T) {
	t.Parallel()
	u, out, _ := styledUI(true, true) // -o json turns the color off
	if err := u.Rows(u.Err, sampleRows[:1]); err != nil {
		t.Fatal(err)
	}
	errOut := u.Err.(interface{ String() string }).String()
	if errOut != "ok  key pair  kept ~/.ssh/cloudkit/web\n" {
		t.Errorf("stderr = %q", errOut)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", out.String())
	}
}

func TestRowsKeepALineBlockUnderItsName(t *testing.T) {
	t.Parallel()
	u, out, _ := styledUI(false, false)
	rows := []Row{{Result: ResultOK, Name: "Add the host entry web:\n  Host web\n    User me"}, {Result: ResultOK, Name: "Add the Include line"}}
	if err := u.Rows(u.Out, rows); err != nil {
		t.Fatal(err)
	}
	want := "ok  Add the host entry web:\n      Host web\n        User me\nok  Add the Include line\n"
	if out.String() != want {
		t.Errorf("rows =\n%q\nwant\n%q", out.String(), want)
	}
}
