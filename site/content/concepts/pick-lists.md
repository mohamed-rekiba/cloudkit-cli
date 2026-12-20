# Pick lists

When a command needs a name and you give none, `ck` shows a pick list in a terminal. You move with the arrow keys, filter with `/`, and pick with enter.

```text
│ ◆ Pick an AWS profile  ↑↓ move · / filter · enter pick
│     PROFILE     ACCOUNT         REGION
│   ○ my-dev      2222-2222-2222  us-east-1
│ > ● my-profile  1111-1111-1111  us-east-1  current
```

The row in use has the label `current`, and the cursor starts on it.

## How ck finds a name

A lookup is a call to the cloud that turns a name into what the command needs, such as the ID of an instance. `ck` uses the first source that gives an answer:

1. The argument, such as `ck aws ec2 stop my-instance`.
2. The flags, such as `--profile` or `-c my-cluster`.
3. The session of the terminal. See [Sessions and terminals](sessions.md).
4. The saved context. `ck aws ecs use` saves a cluster and a service for one AWS profile. For ECS the order is: the flags, then `CK_ECS_CLUSTER` and `CK_ECS_SERVICE`, then the saved context.
5. The only choice.
6. A pick list.

## An instance by name

An instance is a name (the Name tag on AWS) or an ID.

- A name that matches one instance is used with no question.
- A name that matches none fails, and the hint names the command that lists the names:

  ```text
  ✗ no instance named "my-instance"
    try: ck aws ec2 ls
  ```

- A name that matches more than one shows a pick list: `2 instances are named "my-instance". Pick one`.
- A name that you type is never filtered by state. `ck aws ec2 stop my-instance` finds the instance in any state.

## What a list shows

With no name, the list keeps the choices that fit the command:

| Command | Rows in the list |
|---|---|
| `start` | Stopped instances. |
| `stop`, `restart`, `ssh`, `port-forward`, `prepare`, `host add` | Running instances. |

An instance list has the columns `NAME`, `ID`, `STATE`, and `ZONE`. When no row fits, the command fails and names the next step:

```text
✗ no running instance: all are stopped
  try: ck aws ec2 start
```

## The only choice

When a lookup finds one choice, `ck` takes it with no question, and says so:

```text
Using the only profile: my-profile
```

The profile lists of `session`, `switch`, and `login`, the ECS lookups, and the configuration list of `ck gcp session` work this way. With more than one choice and no terminal, the command fails and names the choices.

## No terminal

A pick list needs a person at a terminal. There is no pick list when stdin or stderr is not a terminal, or with `-o json`. The command then fails before it calls the cloud, and names the command that lists the choices:

```text
✗ name the instance. There is no pick list without a terminal, or with -o json
  try: ck aws ec2 ls
```

When `ck` has the choices already, it lists them in the error:

```text
✗ name the profile. There is no pick list without a terminal, or with -o json
  Name one of these:
    my-profile
    my-project
```

In a script, name each object. To get the names, run the `ls` command with `-o json`.

## Pick flags

A pick flag names a cloud object, and shows a pick list when you give it with no value. Examples are `--rds` and `--cache` on `ec2 port-forward`, and `-c`, `-s`, `--task`, and `--container` on the `ecs` commands.

Each pick flag takes its value in three forms:

| Form | What happens |
|---|---|
| `--rds my-db` | The value is `my-db`. |
| `--rds=my-db` | The same. |
| `--rds` | No value: a pick list of the databases. |

A pick flag is bare when it is the last word, or when the next word starts with a dash. So `ck aws ec2 port-forward --rds --local 15432` shows the list of the instances, then the list of the databases.

- Put the instance first. A bare flag takes the next word as its value when that word has no dash. Write `ck aws ec2 port-forward web-1 --rds`, not `ck aws ec2 port-forward --rds web-1`.
- A bare `-c` or `-s` skips `CK_ECS_CLUSTER`, `CK_ECS_SERVICE`, and the saved context, and shows the list.
- A bare `--task` or `--container` is the same as no flag: the only choice, else a list.
- With no terminal, a bare flag fails before any call, the same as a missing name. Give the value: `--rds=my-db`.
