# Install

Pick one way to install `ck`. Then load it in your shell, and check the tools it needs.

## Install the program

=== "macOS and Linux"

    ```sh
    curl -fsSL https://mohamed-rekiba.github.io/cloudkit-cli/install.sh | sh
    ```

    The script finds the latest release, checks the archive against `checksums.txt`, and puts `ck` in `~/.local/bin`. If that folder is not on your `PATH`, the script says what to add. At the end it asks "Load ck in your shell?".

    Read [the script](https://mohamed-rekiba.github.io/cloudkit-cli/install.sh) before you run it.

=== "Windows"

    Run this in PowerShell:

    ```powershell
    irm https://mohamed-rekiba.github.io/cloudkit-cli/install.ps1 | iex
    ```

    The script works in Windows PowerShell 5.1 and in PowerShell 7. It puts `ck.exe` in `%LOCALAPPDATA%\Programs\cloudkit\bin` and adds that folder to the `PATH` of your user, never of the machine.

    Read [the script](https://mohamed-rekiba.github.io/cloudkit-cli/install.ps1) before you run it.

=== "Homebrew"

    ```sh
    brew install --cask mohamed-rekiba/tap/cloudkit
    ```

    This needs Homebrew on macOS or Linux.

=== "Go"

    ```sh
    go install github.com/mohamed-rekiba/cloudkit-cli/cmd/ck@latest
    ```

    This builds `ck` from source. It needs Go. The program lands in the `bin` folder of your Go path.

Settings for the install scripts:

| Variable | What it does |
|---|---|
| `CK_VERSION` | Install this version in place of the latest. |
| `CK_INSTALL_DIR` | Install in this folder. |
| `CK_NO_MODIFY_RC` | Do not offer to load `ck` in your shell. |
| `CK_NO_MODIFY_PATH` | Windows only. Do not change the `PATH`. |

## Load ck in your shell

```sh
ck shell install
```

`ck` names the startup file, for example `~/.zshrc`, and asks before it adds one marked line. The line loads the prompt hook and the tab completion. Without the prompt hook, a session command cannot change your terminal. Open a new terminal after this step.

`ck shell install` takes `zsh`, `bash`, or `powershell`. Add `--print` to see what it would do and change nothing.

## Check the tools

```sh
ck doctor
```

`ck` runs the tools you already have. It does not ship them:

| Tool | Needed for |
|---|---|
| AWS CLI v2 | Every `ck aws` command |
| `session-manager-plugin` | Shells, tunnels, port forwards, and `sync` on AWS |
| `gcloud` | Every `ck gcp` command |
| `ssh` and `rsync` | `sync`, tunnels, and host entries |

`ck doctor` changes nothing. It prints the fix for each problem. To let it make the local fixes, run `ck doctor --fix`. It asks before each one.

## Update

```sh
ck update
```

`ck update` installs the latest release in place of the running program, after it checks the archive. To only look, run `ck update --check`. To pick a version, run `ck update --version 1.2.3`.

If Homebrew installed `ck`, run `brew upgrade --cask cloudkit`. `ck update` prints this command and changes nothing.

## Uninstall

1. Remove the startup line and the shell file:

    ```sh
    ck shell uninstall
    ```

2. Delete the program. For the install script, delete `~/.local/bin/ck`. On Windows, delete the folder `%LOCALAPPDATA%\Programs\cloudkit`. For Homebrew, run `brew uninstall --cask cloudkit`.
