# 0013: Drop-in folders for the shell file

## Status

accepted

## Decision

When a drop-in folder exists, `ck shell install` writes the marked block into its own file in that folder, `ck.zsh` or `ck.bash`, and leaves the startup file as it is. A drop-in folder is one of these:

- For zsh, the custom folder of Oh My Zsh: `ZSH_CUSTOM`, else `$ZSH/custom` when it exists. Oh My Zsh loads each `.zsh` file in it.
- A folder that the startup file loads with a glob: `~/.zshrc.d` and `~/.config/zsh/conf.d` for zsh, `~/.bashrc.d` for bash. The glob must match the file name.

The order of the choice is in [../sessions.md](../sessions.md#the-startup-line). A drop-in file that holds only the block is removed by `ck shell uninstall`, and with it nothing is left in the folder.

A drop-in file that is a link, or that sits in a folder that is a link, gets the same question as a linked startup file (see [0009](0009-one-marked-line-in-the-startup-file.md)): the question names the link and the real file, the default answer is no, and `--yes` answers yes. On a no, with no terminal, or when the real file does not qualify, `ck` writes the shell file, prints the block, and exits 0.

## Why

- A user who splits the startup file into a folder, often a folder in a dotfiles repo, wants one file for each tool. A file of its own keeps the line of `ck` out of the files that the user edits by hand.
- The uninstall is plain: delete the file. No edit of a shared file.
- Oh My Zsh users already load their own files from its custom folder, so the file of `ck` follows the way of that setup.
- A drop-in folder is often a link into a dotfiles repo. A write through that link changes the repo, so it needs the same question as a linked `.zshrc`.

## Cost

- The choice of the target has more branches than one startup file, and each branch needs a test.
- A glob that skips the file name, such as `*.sh`, does not count as a loader. `ck` then uses the startup file.
- The target is not the file that the user expects (`~/.zshrc`). The command names the target before it asks.
- `ck` guesses the state of a linked folder that holds no `ck` file yet. It checks the real folder for a write bit and for the Nix store, and not more.

## Where

- [../sessions.md](../sessions.md), [../commands.md](../commands.md)
- `internal/shellinit/detect.go`, `internal/shellinit/loader.go`, `internal/cli/shell.go`
