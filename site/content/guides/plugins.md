# Plugins

A plugin adds a cloud to `ck`. It is a separate program named `ck-cloud-<name>`. You get a plugin from its author. After you add it, `ck <name> <group> ls` and the other instance commands work like they do for AWS and Google Cloud. `ck` keeps the pick lists, the progress, the JSON, and the help.

## Add a plugin

```sh
ck plugin add ./ck-cloud-my-cloud
```

`ck` shows the SHA-256 of the program and asks first. The default answer is no. On yes, it copies the program to the plugins folder, saves the sum in `plugins.json`, and starts the program once to check the handshake.

## List and remove

```sh
ck plugin ls
ck plugin rm my-cloud
```

`ls` checks the SHA-256 of each program. It starts no plugin. `rm` deletes the program and its entry. With no name, it shows a list.

## Trust

A plugin runs with your rights. Add only a plugin that you trust. `ck` runs a plugin only while its program has the saved SHA-256. If the file changes, `ck` stops using it, and you add it again.

The plugins folder is `~/.local/share/cloudkit/plugins` (or `$XDG_DATA_HOME/cloudkit/plugins`), and `%LOCALAPPDATA%\cloudkit\plugins` on Windows.

## Limits

A plugin cloud has no session and no pass-through. If a plugin needs a target, it reads it from its own environment or takes a flag.
