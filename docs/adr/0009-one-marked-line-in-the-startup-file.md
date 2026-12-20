# 0009: One marked line in the startup file, added once, also through a link

## Status

accepted

## Decision

`ck shell install` adds one line to the startup file, between the markers `# >>> Cloud Kit >>>` and `# <<< Cloud Kit <<<`. It adds the line only when no line loads the shell file already. When the startup file is a symlink, `install` follows the link and asks to add the line to the real file.

- The block for zsh is three lines:

  ```sh
  # >>> Cloud Kit >>>
  [ -f "$HOME/.config/cloudkit/shell/ck.zsh" ] && source "$HOME/.config/cloudkit/shell/ck.zsh"
  # <<< Cloud Kit <<<
  ```

  bash and PowerShell get the same form with their own file and words. The block that `install` prints for a file that it does not edit is the same block.
- **Added once.** Before it adds the line, `install` looks for a line that loads the shell file, in the target and in the other startup files of the shell: `source` or `.`, with or without the `[ -f ... ] &&` guard, and with `$HOME`, `~`, or the full path. It skips comment lines. The markers do not count: a line with no markers, added by hand, counts too. When it finds one, it adds nothing and says where the line is.
- **An older block.** A block between `# >>> ck >>>` and `# <<< ck <<<` becomes the block above, with the same yes.
- **A linked file.** `install` follows the whole chain of links to the real file. It asks only when the real file is a regular file that the user can write, and the path is not under `/nix/store`. The question names the link and the real file, and the default answer is no.
- With yes, `install` writes the real file through a temp file in its folder and a rename. The link stays a link.
- With no, with no terminal, or when the real file does not qualify, `install` writes the shell file, prints the block to add to the source of the dotfiles, and exits 0. The message says why it did not edit the file: a link that points nowhere, a file that the user cannot write, or a file that a tool such as Nix builds.
- `ck shell uninstall` finds the line by the same match. It removes the block with its markers, a line with no markers, and any older block. A linked file gets the same question.

## Why

- Many users keep their startup files in a dotfiles repo, linked into place, and add the line there by hand. The block that `install` prints and the block that it writes are the same, so a copy by hand and a run of `install` give the same file.
- The markers name the product, so a reader of the dotfiles knows what the line is for.
- A match on the path, not on the exact text, finds a line that the user wrote by hand. So a second `install` on any machine with the same dotfiles adds no second line.
- A rename over the link would swap the link for a plain file. A rename over the real file keeps the link.
- The guard `[ -f ... ] &&` keeps the line harmless on a machine of the same dotfiles that has no `ck`.
- One line that loads a file that `ck` owns lets the shell code change with each release, with no second edit of the startup file.

## Cost

- `ck` changes a file in a repo of the user, and the change can reach other machines through a commit. The command names the target and asks first.
- A line that loads the shell file in a way that the match does not know, such as through a variable of the user, is not found, so `install` adds a second line. `ck doctor` then shows two loads.
- A dotfiles tool that builds the file from a template, such as a `.tmpl` file of chezmoi, overwrites the line at its next run. The check for `/nix/store` covers Nix only. For other tools, the user answers no.
- The shell file goes stale when the binary changes with no `ck update`, for example with `brew upgrade`. `CK_SHELL_VERSION` lets `ck doctor` say so, and `ck shell install` writes the file again.
- The question adds one step to `install` for a linked file.

## Where

- [../sessions.md](../sessions.md), [../commands.md](../commands.md), [../screens.md](../screens.md)
- `internal/shellinit/install.go`, `internal/shellinit/loader.go`, `internal/cli/shell.go`, `internal/cli/shell_offer.go`
