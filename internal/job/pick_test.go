package job_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// fakePrompter stands in for the terminal. It picks the row at index answer
// and keeps the question it got, so a test can check the pick list.
type fakePrompter struct {
	canPick  bool
	answer   int
	err      error
	titles   []string
	options  [][]string
	headers  [][]string
	currents []int
}

func (p *fakePrompter) CanPick() bool { return p.canPick }

func (p *fakePrompter) Choose(_ context.Context, c ui.Choices) (int, error) {
	p.titles = append(p.titles, c.Title)
	p.options = append(p.options, ui.AlignRows(c.Rows))
	p.headers = append(p.headers, c.Header)
	p.currents = append(p.currents, c.Current)
	return p.answer, p.err
}

// row makes one choice with the same columns as the pick list of instances.
func row(name, id string, s job.State, zone string) job.Choice {
	return job.Choice{Value: name, Label: name + " (" + id + ", " + string(s) + ")", Cells: []string{name, id, string(s), zone}, State: s}
}

func TestPickWithANameThatMatchesOneReturnsItWithoutAsking(t *testing.T) {
	t.Parallel()
	p := &fakePrompter{}
	lk := fakeLookup([]job.Choice{row("my-instance", "i-0123456789abcdef0", job.StateRunning, "us-east-1a")})

	got, err := job.Pick(t.Context(), p, lk, "my-instance")

	if err != nil || got.Value != "my-instance" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if len(p.titles) != 0 {
		t.Errorf("asked %q, want no question", p.titles)
	}
}

func TestPickWithANameThatMatchesTwoAsksWithTheLabels(t *testing.T) {
	t.Parallel()
	p := &fakePrompter{canPick: true, answer: 1}
	a := row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a")
	b := row("web", "i-0123456789abcdef1", job.StateStopped, "us-east-1b")
	lk := fakeLookup([]job.Choice{a, b})

	got, err := job.Pick(t.Context(), p, lk, "web")

	if err != nil {
		t.Fatal(err)
	}
	if got.Label != b.Label {
		t.Errorf("got %q, want the second choice", got.Label)
	}
	if want := `2 instances are named "web". Pick one`; len(p.titles) != 1 || p.titles[0] != want {
		t.Errorf("titles = %q, want %q", p.titles, want)
	}
	if want := ui.AlignRows([][]string{a.Cells, b.Cells}); !slices.Equal(p.options[0], want) {
		t.Errorf("options = %q, want %q", p.options[0], want)
	}
}

func TestPickWithANameThatMatchesNoneFailsWithTheHint(t *testing.T) {
	t.Parallel()
	lk := fakeLookup([]job.Choice{row("my-instance", "i-0123456789abcdef0", job.StateRunning, "us-east-1a")})

	_, err := job.Pick(t.Context(), &fakePrompter{canPick: true}, lk, "nope")

	assertHinted(t, err, `no instance named "nope"`, "ck aws ec2 ls")
}

func TestPickOnATerminalShowsTheAlignedRowsAndReturnsTheChoice(t *testing.T) {
	t.Parallel()
	p := &fakePrompter{canPick: true, answer: 1}
	lk := fakeLookup([]job.Choice{
		row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a"),
		row("my-instance", "i-0123456789abcdef1", job.StateRunning, "us-east-1b"),
	})

	got, err := job.Pick(t.Context(), p, lk, "")

	if err != nil || got.Value != "my-instance" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if p.titles[0] != "Pick an instance" {
		t.Errorf("title = %q", p.titles[0])
	}
	want := []string{
		"web          i-0123456789abcdef0  running  us-east-1a",
		"my-instance  i-0123456789abcdef1  running  us-east-1b",
	}
	if !slices.Equal(p.options[0], want) {
		t.Errorf("options = %q, want %q", p.options[0], want)
	}
}

func TestPickUsesTheLabelWhenTheChoiceHasNoCells(t *testing.T) {
	t.Parallel()
	p := &fakePrompter{canPick: true}
	lk := fakeLookup([]job.Choice{{Value: "us-east-1", Label: "us-east-1 (N. Virginia)"}})

	if _, err := job.Pick(t.Context(), p, lk, ""); err != nil {
		t.Fatal(err)
	}

	if want := []string{"us-east-1 (N. Virginia)"}; !slices.Equal(p.options[0], want) {
		t.Errorf("options = %q, want %q", p.options[0], want)
	}
}

func TestPickWithoutANameFailsBeforeAnyCallWithoutATerminal(t *testing.T) {
	t.Parallel()
	calls := 0
	lk := fakeLookup(nil)
	lk.Find = func(context.Context, string) ([]job.Choice, error) { calls++; return nil, nil }

	_, err := job.Pick(t.Context(), &fakePrompter{canPick: false}, lk, "")

	assertHinted(t, err, "name the instance. There is no pick list without a terminal, or with -o json", "ck aws ec2 ls")
	if calls != 0 {
		t.Errorf("Find ran %d times, want 0", calls)
	}
}

func TestNeedFailsOnlyWithNoNameAndNoPickList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		canPick bool
		ref     string
		wantErr bool
	}{
		{"a name", false, "web", false},
		{"no name, a pick list", true, "", false},
		{"no name, no pick list", false, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := job.Need(&fakePrompter{canPick: tt.canPick}, fakeLookup(nil), tt.ref)

			if (err != nil) != tt.wantErr {
				t.Errorf("err = %v, want an error: %v", err, tt.wantErr)
			}
			if err != nil && ui.HintOf(err) != "ck aws ec2 ls" {
				t.Errorf("hint = %q", ui.HintOf(err))
			}
		})
	}
}

func TestPickFiltersTheListByState(t *testing.T) {
	t.Parallel()
	list := []job.Choice{
		row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a"),
		row("db", "i-0123456789abcdef1", job.StateStopped, "us-east-1a"),
	}
	tests := []struct {
		name string
		want job.State
		pick string
	}{
		{"start lists stopped", job.StateStopped, "db"},
		{"stop lists running", job.StateRunning, "web"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := &fakePrompter{canPick: true}

			got, err := job.Pick(t.Context(), p, fakeLookup(list).Wanting(tt.want), "")

			if err != nil || got.Value != tt.pick {
				t.Fatalf("got %+v, %v; want %s", got, err, tt.pick)
			}
			if len(p.options[0]) != 1 {
				t.Errorf("options = %q, want one row", p.options[0])
			}
		})
	}
}

func TestPickDoesNotFilterAName(t *testing.T) {
	t.Parallel()
	lk := fakeLookup([]job.Choice{row("db", "i-0123456789abcdef1", job.StateStopped, "us-east-1a")}).Wanting(job.StateRunning)

	got, err := job.Pick(t.Context(), &fakePrompter{}, lk, "db")

	if err != nil || got.Value != "db" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestPickFailsWithAHintWhenNoRowFits(t *testing.T) {
	t.Parallel()
	running := row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a")
	stopped := row("db", "i-0123456789abcdef1", job.StateStopped, "us-east-1a")
	tests := []struct {
		name     string
		list     []job.Choice
		want     job.State
		start    string
		empty    string
		wantErr  string
		wantHint string
	}{
		{"nothing exists", nil, "", "", "", "no instance found", "ck aws ec2 ls"},
		{"nothing exists, own hint", nil, "", "", "ck aws ec2 run", "no instance found", "ck aws ec2 run"},
		{"start, all running", []job.Choice{running}, job.StateStopped, "ck aws ec2 start", "", "no stopped instance: all are running", "ck aws ec2 ls"},
		{"stop, all stopped", []job.Choice{stopped}, job.StateRunning, "ck aws ec2 start", "", "no running instance: all are stopped", "ck aws ec2 start"},
		{"stop, all stopped, no start hint", []job.Choice{stopped}, job.StateRunning, "", "", "no running instance", "ck aws ec2 ls"},
		{"stop, only pending", []job.Choice{row("web", "i-0123456789abcdef0", job.StatePending, "us-east-1a")}, job.StateRunning, "ck aws ec2 start", "", "no running instance", "ck aws ec2 ls"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := &fakePrompter{canPick: true}
			lk := fakeLookup(tt.list).Wanting(tt.want)
			lk.StartHint, lk.EmptyHint = tt.start, tt.empty

			_, err := job.Pick(t.Context(), p, lk, "")

			assertHinted(t, err, tt.wantErr, tt.wantHint)
			if len(p.titles) != 0 {
				t.Errorf("asked %q, want no question", p.titles)
			}
		})
	}
}

func TestPickPassesOnAFailedFindAndAFailedAnswer(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	lk := fakeLookup(nil)
	lk.Find = func(context.Context, string) ([]job.Choice, error) { return nil, boom }
	if _, err := job.Pick(t.Context(), &fakePrompter{canPick: true}, lk, ""); !errors.Is(err, boom) {
		t.Errorf("find error = %v, want boom", err)
	}

	lk = fakeLookup([]job.Choice{row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a")})
	if _, err := job.Pick(t.Context(), &fakePrompter{canPick: true, err: boom}, lk, ""); !errors.Is(err, boom) {
		t.Errorf("answer error = %v, want boom", err)
	}
}

func assertHinted(t *testing.T, err error, wantText, wantHint string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %q", wantText)
	}
	if err.Error() != wantText {
		t.Errorf("error = %q, want %q", err.Error(), wantText)
	}
	if got := ui.HintOf(err); got != wantHint {
		t.Errorf("hint = %q, want %q", got, wantHint)
	}
}

func TestPickPassesTheHeaderOfTheLookupToThePrompter(t *testing.T) {
	t.Parallel()
	p := &fakePrompter{canPick: true}
	lk := fakeLookup([]job.Choice{row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a")})
	lk.Header = []string{"NAME", "ID", "STATE", "ZONE"}

	if _, err := job.Pick(t.Context(), p, lk, ""); err != nil {
		t.Fatal(err)
	}

	if want := []string{"NAME", "ID", "STATE", "ZONE"}; !slices.Equal(p.headers[0], want) {
		t.Errorf("header = %q, want %q", p.headers[0], want)
	}
}

func TestPickRunsTheFetchInsideTheWaitAndAsksAfterIt(t *testing.T) {
	t.Parallel()
	p := &fakePrompter{canPick: true}
	var events []string
	lk := fakeLookup([]job.Choice{row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a"), row("db", "i-0123456789abcdef1", job.StateRunning, "us-east-1b")})
	find := lk.Find
	lk.Find = func(ctx context.Context, ref string) ([]job.Choice, error) {
		events = append(events, "find")
		return find(ctx, ref)
	}
	lk.Wait = func(ctx context.Context, label string, fn func(context.Context) error) error {
		events = append(events, "wait:"+label)
		err := fn(ctx)
		events = append(events, "wait ends")
		return err
	}
	prompt := &orderPrompter{fakePrompter: p, events: &events}

	if _, err := job.Pick(t.Context(), prompt, lk, ""); err != nil {
		t.Fatal(err)
	}

	want := []string{"wait:Listing instances", "find", "wait ends", "ask"}
	if !slices.Equal(events, want) {
		t.Errorf("events = %q, want %q", events, want)
	}
}

type orderPrompter struct {
	*fakePrompter
	events *[]string
}

func (p *orderPrompter) Choose(ctx context.Context, c ui.Choices) (int, error) {
	*p.events = append(*p.events, "ask")
	return p.fakePrompter.Choose(ctx, c)
}

func TestPickAppliesTheTimeoutOfTheLookupOnce(t *testing.T) {
	t.Parallel()
	lk := fakeLookup([]job.Choice{row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a")})
	lk.Timeout = func() time.Duration { return 50 * time.Millisecond }
	lk.Find = func(ctx context.Context, _ string) ([]job.Choice, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}

	_, err := job.Pick(t.Context(), &fakePrompter{canPick: true}, lk, "")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the deadline of the lookup", err)
	}
}

func TestAutoPickTakesOneItemWithNoTerminalAndNoName(t *testing.T) {
	t.Parallel()
	lk := fakeLookup([]job.Choice{row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a")})
	lk.AutoPick = true

	got, err := job.Pick(t.Context(), &fakePrompter{}, lk, "")

	if err != nil || got.Value != "web" {
		t.Errorf("got %+v, %v; want the one item with no prompt", got, err)
	}
}

func TestAutoPickWithTwoItemsAndNoTerminalFailsWithTheHint(t *testing.T) {
	t.Parallel()
	lk := fakeLookup([]job.Choice{
		row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a"),
		row("db", "i-0123456789abcdef1", job.StateRunning, "us-east-1b"),
	})
	lk.AutoPick = true

	_, err := job.Pick(t.Context(), &fakePrompter{}, lk, "")

	want := "name the instance. There is no pick list without a terminal, or with -o json\nName one of these:\n  web (i-0123456789abcdef0, running)\n  db (i-0123456789abcdef1, running)"
	assertHinted(t, err, want, "ck aws ec2 ls")
}

func TestPickShowsTheTitleOfTheLookupWhenItHasOne(t *testing.T) {
	t.Parallel()
	p := &fakePrompter{canPick: true}
	lk := fakeLookup([]job.Choice{
		row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a"),
		row("my-instance", "i-0123456789abcdef1", job.StateRunning, "us-east-1b"),
	})
	lk.Title = "Pick an SSO profile"

	if _, err := job.Pick(t.Context(), p, lk, ""); err != nil {
		t.Fatal(err)
	}
	if p.titles[0] != "Pick an SSO profile" {
		t.Errorf("title = %q, want the title of the lookup", p.titles[0])
	}
}

func TestNeedNameFailsOnlyWithNoNameAndNoPickList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		canPick bool
		ref     string
		wantErr bool
	}{
		{"a name", false, "web", false},
		{"no name, a pick list", true, "", false},
		{"no name, no pick list", false, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := job.NeedName(&fakePrompter{canPick: tt.canPick}, "instance", "ck aws ec2 ls", tt.ref)

			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want an error: %v", err, tt.wantErr)
			}
			if err == nil {
				return
			}
			var nameErr *job.NameRequiredError
			if !errors.As(err, &nameErr) || nameErr.What != "instance" {
				t.Errorf("err = %v, want a *job.NameRequiredError for the instance", err)
			}
			if ui.HintOf(err) != "ck aws ec2 ls" {
				t.Errorf("hint = %q, want ck aws ec2 ls", ui.HintOf(err))
			}
		})
	}
}

func TestPickWithoutANameFailsWithANameRequiredError(t *testing.T) {
	t.Parallel()
	lk := fakeLookup([]job.Choice{row("web", "i-0123456789abcdef0", job.StateRunning, "us-east-1a")})

	_, err := job.Pick(t.Context(), &fakePrompter{canPick: false}, lk, "")

	var nameErr *job.NameRequiredError
	if !errors.As(err, &nameErr) {
		t.Errorf("err = %v, want a *job.NameRequiredError", err)
	}
}
