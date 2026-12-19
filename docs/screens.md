# Screens

This page describes what a person sees when a command runs: the rail, the badge, rows, the result box, waits, questions, and errors. It ends with the plain form and the rules for color. For lookups and exit codes, see [behaviour.md](behaviour.md).

All screen code is in `internal/ui`. A command builds its screen from the calls of that package and never writes an escape code itself.

- [Where output goes](#where-output-goes)
- [The rail](#the-rail)
- [The badge](#the-badge)
- [Marks](#marks)
- [Rows](#rows)
- [The result box](#the-result-box)
- [Waits and progress](#waits-and-progress)
- [The live line](#the-live-line)
- [Questions](#questions)
- [Pick lists](#pick-lists)
- [Errors](#errors)
- [Tables](#tables)
- [The plain form](#the-plain-form)
- [Color](#color)

## Where output goes

- stdout holds data: a table, or JSON. A script reads it.
- stderr holds everything else: the rail, waits, warnings, questions, and errors.

Each stream has its own color setting. A shell that reads stdout with `$(...)` makes stdout a pipe while stderr stays a terminal. The rail still shows on stderr, and stdout stays clean.

## The rail

The rail is the vertical line down the left side of the output of one command. A badge opens it, and a mark closes it. The text sits to the right of the rail.

```text
╭  AWS  session  my-profile
│
│ ✔ Checked the credentials  my-profile · us-east-1 0.84s
│
│ ✔ Session ───────────────────────────╮
│   Account  1111-1111-1111            │
│   Profile  my-profile                │
│   Region   us-east-1                 │
├──────────────────────────────────────╯
╰
```

- `╭` opens the rail. The title has the badge, then the command path, then the arguments as you typed them, in dim text. In the sample, `my-profile` is the argument.
- An empty rail line (`│`) separates blocks.
- `╰` closes the rail. It can carry a mark and a text, such as `╰ ■ my-host  closed after 1h02m`, or a next step: `╰ ✔ done · next: source ~/.config/cloudkit/shell/ck.zsh`.
- A line is `│`, a space, a mark, a space, and the text. A line with no mark hangs under the text of the line above.
- A name in backticks shows in cyan, and the backticks go.
- A long line wraps on words, and never inside a name in backticks. A line never reaches the last column of the terminal.
- The output of a system tool, such as `aws sso login`, hangs on the rail in dim text, one line at a time. The color codes of the tool are dropped.

The rail shows only when stderr can show color and the output is not `-o json`. Otherwise `ck` writes the same facts as plain lines. See [the plain form](#the-plain-form).

A command that fails closes the rail first, then prints the error. See [Errors](#errors).

## The badge

The badge is the colored label of the cloud at the start of the rail: `AWS` or `GCP`. A cloud that a plugin adds gets a gray badge with its own name. The badge text uses the background color of the terminal, so it reads on a light theme and on a dark one.

The target of the command, such as the profile, the region, or the project, comes after the title or in the first lines of the rail.

Without color, the badge is the cloud name in capitals, with no padding: `AWS`.

## Marks

A mark tells the kind of a line. Each has a color and a plain word.

| Mark | Color | Plain word | Meaning |
|---|---|---|---|
| `◆` | cyan | `ask` | A question that waits. |
| `✔` | green | `ok` | Done. |
| `▲` | yellow | `warn` | A warning. |
| `✘` | red | `fail` | A failure. |
| `●` | cyan | `note` | A note. |
| `■` | dim | `stop` | Closed. |

## Rows

A row is the result of one check or one step.

On the rail, a row is the mark, the badge, the name, and the detail, in aligned columns. A detail that is too long is cut with `…`. A hint goes on its own line after a dim `→`, with the command in cyan.

```text
│ ✔  AWS  signed in      my-profile · us-east-1
│ ▲  GCP  not signed in  no account
│   → gcloud auth login
│ ✘       ssh            not installed
```

Without a rail, a row is the result as a word, then the name and the detail, in aligned columns. A hint is a line that starts with `try:`, under the detail. Nothing is cut.

```text
ok    key pair  kept ~/.ssh/cloudkit/my-host
warn  Include   not added
fail  doctor
```

A row can carry a block of several lines, such as a host entry. The block goes under the row in dim text, in full.

## The result box

The result box shows one record at the end of a command: an instance, a session, an identity. It has a title with a `✔`, then a dim label and a value for each field.

- The box is as wide as its longest row. It is at least 40 columns wide, and at most the width of the terminal.
- A long value wraps on words, and never inside a name in backticks.
- The time left on credentials has a color: green, yellow under 15 minutes, and red when they have ended.

A person at a terminal sees the record once. When stdout is a terminal, the box is the only form. When stdout is a pipe, stdout also gets the table (or the JSON with `-o json`), so a script can read it:

```text
INFO     VALUE
Account  1111-1111-1111
Profile  my-profile
Region   us-east-1
```

With `-o json`, or with no rail, stdout gets the data and nothing else.

A list is the opposite: the table is the content, so stdout always gets it, in a terminal too. A list with no row shows one warning line on the rail, and a terminal gets no empty table. A pipe still gets the header, so a script can read it.

## Waits and progress

A call that takes time shows a spinner and a label on stderr. The spinner is a braille mark that turns. The label is in the present tense: `Checking the credentials`.

- The spinner shows only after 200 ms. A quick call shows nothing.
- On success, a call that showed a spinner leaves one done line in the past tense, with the time it took: `✔ Checked the credentials  my-profile · us-east-1 0.84s`. The time is `12.3ms` under a second, `1.25s` under a minute, and `2m05s` above.
- On failure, the call leaves no line, so the error stands alone.
- A call can add a summary line after the done line, such as `12 files, 3.4 MB`.
- A tool that runs inside a wait, such as `gcloud`, has its output held. With `--verbose`, its lines hang on the rail above the spinner. If the tool fails, its first lines go into the error.

On the rail, the spinner line is `│ ⠒ Checking the credentials`. Without a rail, it is the mark and the label, and it needs stderr to be a terminal that can redraw a line. A pipe, a file, `TERM=dumb`, or `-o json` shows no spinner and no done line.

A tool that owns the terminal, such as `ssh`, never runs inside a wait.

## The live line

A tunnel, a port forward, and `sync --watch` run until you press Ctrl+C. They keep one line up to date on stderr. The line redraws on each change and once a second.

```text
╭  AWS  tunnel  my-host  203.0.113.7:8080 → localhost:8080
│
│ ◐ my-host  connecting  :8080 → localhost:8080
```

| State | Line | Color |
|---|---|---|
| Connecting | `◐ my-host  connecting  :8080 → localhost:8080` | yellow |
| Up for 3 seconds | `● my-host  connected  :8080 → localhost:8080  up 12m` | green |
| Waiting to try again | `◐ my-host  reconnecting in 5s  (try 3)` | yellow |
| `sync --watch` | `● my-host  watching ./app  last sync 10:42  12 files  3.4 MB` | green |

The tools print no sign that the link is up, so the line says "connected" after a try has run for 3 seconds. A drop leaves a red line that stays on the screen. The output of `ssh` or `rsync` goes above the live line, never over it.

The line never wraps. `ck` cuts it with `…` at the width of the terminal, and reads the width again on each draw.

When the job ends, the live line becomes a stop line that stays:

```text
╰ ■ my-host  closed after 1h02m · 3 drops
```

A job that gave up shows a red `✘`: `gave up after 4m · 5 drops`. A watch adds the passes: `closed after 12m · 14 syncs · 1 drop`.

Without a live line, each change is one log line, and the stop line is `Tunnel closed.`, `Sync closed.`, or `Port forward closed.`

## Questions

A question asks a person to answer yes or no. It shows on stderr. With color, it has a cyan `◆` before the text. The buttons sit at the left, under the question, with a `●` on the default answer and a `○` on the other.

After the answer, the question becomes one line on the rail:

```text
│ ✔ Stop my-instance? Yes
│ ✔ Stop my-instance? Yes (--yes)
│ ● Stop my-instance? No
```

- The default answer. A destructive command defaults to no. A question that you asked for by running the command, such as `ck shell install`, defaults to yes.
- `--yes` answers yes with no prompt, and the line says `(--yes)`.
- An answer of no stops the command. The rail ends with `╰ ▲ stopped: you answered no`, and the exit code is 1. `ck` does not print the error again.
- With no terminal, the command fails and does nothing, unless you pass `--yes`: `There is no terminal to ask. Pass --yes to go on`.
- Ctrl+C cancels the question and the command.

## Pick lists

A pick list shows a title, a header over the columns, and one row for each choice. The keys show on the line of the title: `↑↓ move · / filter · enter pick`. A list of instances has the columns `NAME`, `ID`, `STATE`, and `ZONE`.

The active row has a cyan `> ●`, and the other rows have a dim `○`. The row in use has a dim `current` at its end, and the cursor starts on it. After you pick, the list becomes one line on the rail:

```text
│ ✔ Pick an instance my-instance
```

A list with more than one column always has a header. Without a terminal there is no list: see [behaviour.md](behaviour.md#no-terminal).

## Errors

An error goes to stderr after the output of the command. It has a cause, and often a hint: the next command to run.

With color, a red block shows the cause, and the hint sits under it:

```text
 ✗ ERROR  no instance named "my-instance"
     try  ck aws ec2 ls
```

The word `try` is dim, and the command is cyan, like a command in the help.

On an open rail, the error closes the rail with a bare `╰`, leaves one empty line, and then prints the block with a `✘`:

```text
╭  AWS  ec2 stop  my-instance
│
│ ✔ Finding my-instance 0.52s
╰

 ✘ ERROR  no instance named "my-instance"
     try  ck aws ec2 ls
```

The cause and the hint wrap or are cut to the width of the terminal. A cause of more than one line keeps its lines under the first. A name in backticks shows in cyan.

The plain form has no badge and no color:

```text
✗ no instance named "my-instance"
  try: ck aws ec2 ls
```

An error with no hint prints the first line only. An error that the rail shows already, such as an answer of no, prints nothing more. The exit codes are in [behaviour.md](behaviour.md#errors-and-exit-codes).

## Tables

A table has no lines around it. The columns sit two spaces apart, the header is bold with color, and the last column has no padding.

```text
NAME         ID                   STATE    TYPE      PUBLIC IP    ZONE
my-instance  i-0123456789abcdef0  running  t3.micro  203.0.113.7  us-east-1a
```

With color, a state word has a color:

| Color | Words |
|---|---|
| green | `running`, `ok`, `available`, `active`, `healthy`, `stable` |
| yellow | `pending`, `starting`, `stopping`, `provisioning`, `warn` |
| red | `stopped`, `terminated`, `fail`, `unhealthy`, `error` |

A missing value shows as `-`. With `-o json`, the data is JSON: see [behaviour.md](behaviour.md#output-formats).

## The plain form

The plain form is the output with no color and no rail. `ck` uses it when a stream is not a terminal, when `NO_COLOR` is set, and when `TERM=dumb`.

| Feature | It shows when |
|---|---|
| Color on stdout | stdout is a terminal, `NO_COLOR` is empty, and `TERM` is not `dumb`. |
| Color and the rail on stderr | The same rules, for stderr. The rail also needs that the output is not `-o json`. |
| A spinner or a live line | stderr is a terminal, `TERM` is not `dumb`, and the output is not `-o json`. `NO_COLOR` keeps it, with no color. |
| A question | stdin and stderr are terminals. |
| A pick list | The same, and the output is not `-o json`. |

In the plain form:

- The rail is gone. Each fact is one line on stderr, such as `Logged in with profile my-profile.`
- A warning starts with `Warning:`.
- A row is `ok`, `warn`, or `fail`, then the name and the detail.
- An error is `✗ cause`, then `  try: hint`.
- The marks of the rail and the box are gone. A table or JSON on stdout holds the record.

A session command in the plain form, with stderr and stdout both in a pipe:

```text
$ ck aws session my-profile 2>&1 | cat
Logged in with profile my-profile.
INFO     VALUE
Account  1111-1111-1111
Profile  my-profile
Region   us-east-1
```

The first line is on stderr, and the table is on stdout.

## Color

The colors are the 16 ANSI colors, so each terminal theme picks the shades. One palette serves a light and a dark background.

| Tone | Color | Used for |
|---|---|---|
| ok | green | done marks, `running`, time left |
| warn | yellow | warnings, `pending`, time under 15 minutes |
| fail | red | failures, `stopped`, ended credentials |
| dim | gray | the rail, labels, hints, times |
| note | cyan | notes, questions, names in backticks, next steps |
| accent | bold blue | titles of sections |

The badge of AWS is yellow, the badge of GCP is blue, and any other badge is gray.

For each stream:

- stdout shows color when it is a terminal, `NO_COLOR` is empty, and `TERM` is not `dumb`. It colors the table headers and the state words.
- stderr shows color under the same rules. The rail, the badge, the marks, the spinner, and the error block follow it.
- `-o json` turns color off on both streams.
- The help (`ck --help`) uses the same palette.

A set `NO_COLOR` turns color off. A terminal can still show a spinner then. `TERM=dumb` turns off color and motion, because a dumb terminal cannot redraw a line.
