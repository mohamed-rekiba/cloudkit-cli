# Installs ck, the cloudkit command, from a GitHub release, on Windows.
#
#   irm https://mohamed-rekiba.github.io/cloudkit-cli/install.ps1 | iex
#
# Settings, all optional, as environment variables:
#   CK_VERSION         the version to install, such as 1.2.0. Default: the latest release.
#   CK_INSTALL_DIR     the folder for ck.exe. Default: $env:LOCALAPPDATA\Programs\cloudkit\bin.
#   CK_NO_MODIFY_PATH  set to 1 to leave the PATH of the user as it is.
#   CK_NO_MODIFY_RC    set to 1, or pass --no-modify-rc to a script file, to skip
#                      the question that loads ck in your shell.
#
# At the end, the script asks "Load ck in your shell? [Y/n]". On yes, it
# runs ck shell install --yes. With no console to ask, it skips the
# question and prints the command to run.
#
# The script checks the archive against checksums.txt of the release
# before it installs anything. It runs in Windows PowerShell 5.1 and in
# PowerShell 7. It never calls exit when a person pipes it to iex, because
# that would close the shell of the person.

# CK_BASE_URL points the tests at a folder of fake releases. CK_OS and
# CK_ARCH let the tests pick the system. A user has no need for them.

# Get-HostOs returns windows, or the name of another system.
function Get-HostOs {
    if ($env:CK_OS) { return $env:CK_OS }
    # PowerShell 5.1 runs on Windows only, and has no $IsWindows variable.
    if ($PSVersionTable.PSVersion.Major -lt 6 -or $IsWindows) { return 'windows' }
    return 'other'
}

# Get-HostArch returns amd64 or arm64, from the OS and not from the process,
# so a 32-bit PowerShell on a 64-bit system gets the right build.
function Get-HostArch {
    $name = $env:CK_ARCH
    if (-not $name) {
        try {
            $name = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
        } catch {
            $name = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
        }
    }
    switch -Regex ($name) {
        '^(X64|AMD64)$' { return 'amd64' }
        '^(Arm64|ARM64)$' { return 'arm64' }
        default { throw "cloudkit has no build for $name. It runs on amd64 and arm64." }
    }
}

# Get-LatestVersion reads the tag from the redirect of releases/latest, so
# it needs no GitHub API call and no token.
function Get-LatestVersion([string]$BaseUrl) {
    $url = "$BaseUrl/latest"
    $location = ''
    try {
        $req = [System.Net.WebRequest]::Create($url)
        if ($req -is [System.Net.HttpWebRequest]) {
            $req.AllowAutoRedirect = $false
            $req.Method = 'HEAD'
        }
        $resp = $req.GetResponse()
        try { $location = [string]$resp.Headers['Location'] } finally { $resp.Close() }
    } catch {
        throw "could not reach $url"
    }
    $tag = $location.TrimEnd('/') -replace '^.*/', ''
    if ($tag -notmatch '^v[0-9]') {
        throw "found no release at $BaseUrl. Set CK_VERSION to choose one."
    }
    return $tag.Substring(1)
}

# Get-ChecksumFor finds the sha256 of a file in the text of checksums.txt,
# which has one "<hex>  <file>" line per file.
function Get-ChecksumFor([string]$Path, [string]$File) {
    foreach ($line in Get-Content -LiteralPath $Path) {
        $fields = -split $line
        if ($fields.Count -eq 2 -and $fields[1].TrimStart('*') -eq $File) {
            return $fields[0].ToLowerInvariant()
        }
    }
    return $null
}

# Get-PathWithDir returns the PATH text with Dir added, or the text as it
# is when Dir is in it already.
function Get-PathWithDir([string]$Current, [string]$Dir) {
    $want = $Dir.TrimEnd('\')
    foreach ($entry in $Current.Split(';')) {
        if ($entry.TrimEnd('\') -ieq $want) { return $Current }
    }
    if ($Current -eq '') { return $Dir }
    return $Current.TrimEnd(';') + ';' + $Dir
}

# Add-ToUserPath adds Dir to the PATH of the user in the registry. It keeps
# the machine PATH as it is, and it keeps variables such as %USERPROFILE%
# in the value unexpanded.
function Add-ToUserPath([string]$Dir) {
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
    try {
        $current = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        $new = Get-PathWithDir $current $Dir
        if ($new -ceq $current) { return $false }
        $key.SetValue('Path', $new, [Microsoft.Win32.RegistryValueKind]::ExpandString)
    } finally {
        $key.Close()
    }
    # Windows tells running programs about a changed variable only through a
    # broadcast. Setting and clearing a variable sends it, so a new terminal
    # sees the new PATH without a sign out.
    [Environment]::SetEnvironmentVariable('CK_PATH_REFRESH', '1', 'User')
    [Environment]::SetEnvironmentVariable('CK_PATH_REFRESH', $null, 'User')
    return $true
}

# Save-File fetches a URL into a file. WebClient reads file:// URLs too,
# which Invoke-WebRequest in PowerShell 7 does not.
function Save-File([string]$Url, [string]$Path) {
    $client = New-Object System.Net.WebClient
    try { $client.DownloadFile($Url, $Path) } finally { $client.Dispose() }
}

# Expand-CkExe writes only ck.exe of the zip archive to Dest. It never uses
# an entry name as a path on disk.
function Expand-CkExe([string]$Archive, [string]$Dest) {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [System.IO.Compression.ZipFile]::OpenRead($Archive)
    try {
        $entry = $zip.Entries | Where-Object { $_.FullName -ceq 'ck.exe' } | Select-Object -First 1
        if (-not $entry) { throw "$(Split-Path -Leaf $Archive) holds no ck.exe binary" }
        [System.IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $Dest, $true)
    } finally {
        $zip.Dispose()
    }
}

# Read-ShellAnswer asks whether to load ck in the shell. It returns the
# answer, or $null when there is no console to ask. CK_TTY points the tests
# at a file with the answer. A user has no need for it.
function Read-ShellAnswer {
    if ($env:CK_TTY) {
        if (-not (Test-Path -LiteralPath $env:CK_TTY)) { return $null }
        $lines = [System.IO.File]::ReadAllLines($env:CK_TTY)
        if ($lines.Count -eq 0) { return $null }
        Write-Host 'Load ck in your shell? [Y/n]'
        return $lines[0]
    }
    if (-not [Environment]::UserInteractive -or [Console]::IsInputRedirected) { return $null }
    try { return (Read-Host 'Load ck in your shell? [Y/n]') } catch { return $null }
}

# Invoke-ShellOffer asks to run ck shell install. It never fails the install.
function Invoke-ShellOffer([string]$Ck, [bool]$Skip) {
    $hint = 'Load ck in your shell later with: ck shell install'
    if ($Skip) { Write-Host $hint; return }
    $answer = Read-ShellAnswer
    if ($null -eq $answer) { Write-Host "There is no console to ask. $hint"; return }
    if ($answer -match '^\s*(y|yes)?\s*$') {
        try {
            & $Ck shell install --yes
            if ($LASTEXITCODE -ne 0) { throw "exit code $LASTEXITCODE" }
        } catch {
            Write-Host "ck shell install failed. $hint"
        }
    } else {
        Write-Host $hint
    }
}

function Install-Ck([string[]]$Options = @()) {
    # A failed cmdlet must stop the install, not print a message and go on.
    $ErrorActionPreference = 'Stop'
    # A Windows PowerShell 5.1 that is not set up for TLS 1.2 cannot reach GitHub.
    try { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 } catch { Write-Verbose 'TLS 1.2 is not available to set.' }

    $hostOs = Get-HostOs
    if ($hostOs -ne 'windows') {
        throw "cloudkit has no build for $hostOs with this script. It is for Windows. On Linux and macOS, use install.sh."
    }
    $arch = Get-HostArch

    $baseUrl = if ($env:CK_BASE_URL) { $env:CK_BASE_URL.TrimEnd('/') } else { 'https://github.com/mohamed-rekiba/cloudkit-cli/releases' }
    $dir = $env:CK_INSTALL_DIR
    if (-not $dir) {
        if (-not $env:LOCALAPPDATA) { throw 'LOCALAPPDATA is not set. Set CK_INSTALL_DIR to a folder for ck.exe.' }
        $dir = Join-Path $env:LOCALAPPDATA 'Programs\cloudkit\bin'
    }

    $version = if ($env:CK_VERSION) { $env:CK_VERSION } else { '' }
    $version = $version -replace '^v', ''
    if (-not $version) { $version = Get-LatestVersion $baseUrl }

    $archive = "cloudkit_${version}_windows_${arch}.zip"
    $url = "$baseUrl/download/v$version"
    $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ('ck-install-' + [System.Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        Write-Host "Downloading cloudkit $version for windows/$arch..."
        try { Save-File "$url/$archive" (Join-Path $tmp $archive) } catch { throw "could not download $url/$archive" }
        try { Save-File "$url/checksums.txt" (Join-Path $tmp 'checksums.txt') } catch { throw "could not download $url/checksums.txt" }

        $want = Get-ChecksumFor (Join-Path $tmp 'checksums.txt') $archive
        if (-not $want) { throw "checksums.txt has no line for $archive" }
        $got = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $tmp $archive)).Hash.ToLowerInvariant()
        if ($got -ne $want) { throw "the checksum of $archive does not match checksums.txt. Nothing is installed." }

        Expand-CkExe (Join-Path $tmp $archive) (Join-Path $tmp 'ck.exe')
        New-Item -ItemType Directory -Force -Path $dir | Out-Null
        $target = Join-Path $dir 'ck.exe'
        # Windows refuses to overwrite a running ck.exe, but it allows a
        # rename of one. ck deletes the .old file on its next run.
        $new = Join-Path $dir '.ck.new'
        Copy-Item -LiteralPath (Join-Path $tmp 'ck.exe') -Destination $new -Force
        if (Test-Path -LiteralPath $target) {
            $old = "$target.old"
            Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue
            Move-Item -LiteralPath $target -Destination $old -Force
        }
        Move-Item -LiteralPath $new -Destination $target -Force
        Write-Host "Installed ck $version in $target"
    } finally {
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }

    if ($env:CK_NO_MODIFY_PATH -eq '1') {
        Write-Host "Add $dir to your PATH to run ck from any folder."
    } elseif (Add-ToUserPath $dir) {
        Write-Host "Added $dir to your PATH. Open a new terminal to use it."
        $env:Path = (Get-PathWithDir $env:Path $dir)
    } else {
        $env:Path = (Get-PathWithDir $env:Path $dir)
    }
    $skip = ($env:CK_NO_MODIFY_RC -eq '1') -or ($Options -contains '--no-modify-rc')
    Invoke-ShellOffer $target $skip
    Write-Host 'Check the tools that ck needs with: ck doctor'
}

$ckOk = $true
try {
    Install-Ck $args
} catch {
    $ckOk = $false
    Write-Host "error: $($_.Exception.Message)" -ForegroundColor Red
}
foreach ($name in 'Get-HostOs', 'Get-HostArch', 'Get-LatestVersion', 'Get-ChecksumFor', 'Get-PathWithDir', 'Add-ToUserPath', 'Save-File', 'Expand-CkExe', 'Read-ShellAnswer', 'Invoke-ShellOffer', 'Install-Ck') {
    Remove-Item -Path "Function:\$name" -ErrorAction SilentlyContinue
}
# A script run with -File can exit. A script piped to iex must not, because
# exit would close the shell of the person.
if (-not $ckOk -and $MyInvocation.MyCommand.Path) { exit 1 }
