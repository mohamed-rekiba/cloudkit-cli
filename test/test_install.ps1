# Tests for scripts/install.ps1. They use fake releases in a temp folder
# over file:// URLs, and a local HTTP listener for the redirect of
# releases/latest, so they need no network. They run in Windows PowerShell
# 5.1 and in PowerShell 7.
# Run from the repo root: pwsh -File test/test_install.ps1
$ErrorActionPreference = 'Stop'

$repoRoot = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$install = Join-Path $repoRoot 'scripts/install.ps1'
$psExe = (Get-Process -Id $PID).Path
$onWindows = ($PSVersionTable.PSVersion.Major -lt 6) -or $IsWindows

$work = Join-Path ([System.IO.Path]::GetTempPath()) ('ck-test-' + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null

$script:pass = 0
$script:fail = 0
function Pass([string]$Name) { Write-Host "  PASS: $Name"; $script:pass++ }
function Fail([string]$Name) { Write-Host "  FAIL: $Name" -ForegroundColor Red; $script:fail++ }
function Check([bool]$Ok, [string]$Name, [string]$Detail = '') {
    if ($Ok) { Pass $Name } else { Fail "$Name $Detail" }
}

# A cast reads a Unix path such as /var/x as a relative URI, with an empty
# AbsoluteUri, so the kind is set to Absolute.
function Get-FileUrl([string]$Path) { ([System.Uri]::new($Path, [System.UriKind]::Absolute)).AbsoluteUri }

# New-Release writes a fake release with one archive. $Entries maps the
# names in the zip file to their text.
function New-Release([string]$Version, [string]$Arch, [hashtable]$Entries = $null) {
    if ($null -eq $Entries) { $Entries = @{ 'ck.exe' = "ck $Version"; 'LICENSE' = 'MIT' } }
    $dir = Join-Path $work "releases/download/v$Version"
    $stage = Join-Path $work "stage-$Version-$Arch"
    New-Item -ItemType Directory -Force -Path $dir, $stage | Out-Null
    $files = @()
    foreach ($name in $Entries.Keys) {
        $p = Join-Path $stage $name
        [System.IO.File]::WriteAllText($p, $Entries[$name])
        $files += $p
    }
    $archive = "cloudkit_${Version}_windows_${Arch}.zip"
    $zip = Join-Path $dir $archive
    Compress-Archive -LiteralPath $files -DestinationPath $zip -Force
    $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $zip).Hash.ToLowerInvariant()
    [System.IO.File]::AppendAllText((Join-Path $dir 'checksums.txt'), "$hash  $archive`n")
}

# Invoke-Install runs install.ps1 in a new PowerShell with the fakes, and
# returns the exit code and the text it printed.
function Invoke-Install([string]$Dir, [hashtable]$Overrides = @{}, [string[]]$ScriptArgs = @()) {
    # Windows PowerShell 5.1 turns text on stderr into an error, and the test
    # reads that text instead.
    $ErrorActionPreference = 'Continue'
    $vars = @{
        CK_BASE_URL = (Get-FileUrl (Join-Path $work 'releases'))
        CK_INSTALL_DIR = $Dir
        CK_NO_MODIFY_PATH = '1'
        CK_OS = 'windows'
        CK_ARCH = 'amd64'
        CK_VERSION = ''
        CK_TTY = (Join-Path $work 'no-tty')
        CK_NO_MODIFY_RC = ''
    }
    foreach ($k in $Overrides.Keys) { $vars[$k] = $Overrides[$k] }
    $saved = @{}
    foreach ($k in $vars.Keys) {
        $saved[$k] = [Environment]::GetEnvironmentVariable($k)
        [Environment]::SetEnvironmentVariable($k, $vars[$k])
    }
    try {
        $psArgs = @('-NoProfile', '-NonInteractive')
        if ($onWindows) { $psArgs += @('-ExecutionPolicy', 'Bypass') }
        $psArgs += @('-File', $install)
        $psArgs += $ScriptArgs
        $text = (& $psExe @psArgs 2>&1 | Out-String)
        return [pscustomobject]@{ Code = $LASTEXITCODE; Out = $text }
    } finally {
        foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k]) }
    }
}

function Read-Text([string]$Path) { [System.IO.File]::ReadAllText($Path) }

# Start-FakeServer serves $work over HTTP on a free local port, and answers
# releases/latest with a redirect to the tag $Tag, as GitHub does.
function Start-FakeServer([string]$Tag) {
    $tcp = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
    $tcp.Start()
    $port = $tcp.LocalEndpoint.Port
    $tcp.Stop()
    $listener = New-Object System.Net.HttpListener
    $listener.Prefixes.Add("http://127.0.0.1:$port/")
    $listener.Start()
    $ps = [powershell]::Create()
    [void]$ps.AddScript({
        param($listener, $root, $port, $tag)
        while ($listener.IsListening) {
            try { $ctx = $listener.GetContext() } catch { break }
            $path = $ctx.Request.Url.AbsolutePath
            if ($path -eq '/releases/latest') {
                $ctx.Response.StatusCode = 302
                $ctx.Response.RedirectLocation = "http://127.0.0.1:$port/releases/tag/$tag"
            } else {
                $file = Join-Path $root ($path.TrimStart('/').Replace('/', [string][System.IO.Path]::DirectorySeparatorChar))
                if (Test-Path -LiteralPath $file -PathType Leaf) {
                    $bytes = [System.IO.File]::ReadAllBytes($file)
                    $ctx.Response.OutputStream.Write($bytes, 0, $bytes.Length)
                } else {
                    $ctx.Response.StatusCode = 404
                }
            }
            $ctx.Response.Close()
        }
    }).AddArgument($listener).AddArgument($work).AddArgument($port).AddArgument($Tag)
    $handle = $ps.BeginInvoke()
    return [pscustomobject]@{ Port = $port; Listener = $listener; Ps = $ps; Handle = $handle }
}

function Stop-FakeServer($Server) {
    $Server.Listener.Stop()
    $Server.Listener.Close()
    $Server.Ps.Dispose()
}

try {
    Write-Host '=== install.ps1 ==='

    New-Release '1.2.0' 'amd64'
    New-Release '1.2.0' 'arm64' @{ 'ck.exe' = 'ck 1.2.0 arm64' }

    $a = Join-Path $work 'a'
    $r = Invoke-Install $a @{ CK_VERSION = '1.2.0' }
    Check (($r.Code -eq 0) -and ((Read-Text (Join-Path $a 'ck.exe')) -eq 'ck 1.2.0')) 'installs the archive for windows/amd64' $r.Out

    $left = @(Get-ChildItem -LiteralPath $a -Force | ForEach-Object { $_.Name })
    Check (($left.Count -eq 1) -and ($left[0] -eq 'ck.exe')) 'installs only ck.exe' ($left -join ', ')

    Check ($r.Out.Contains("Add $a to your PATH")) 'says to add the folder to PATH' $r.Out
    Check ($r.Out.Contains('ck doctor') -and $r.Out.Contains('ck shell install') -and (-not $r.Out.Contains('shell-init'))) 'prints the next steps' $r.Out

    $b = Join-Path $work 'b'
    $r = Invoke-Install $b @{ CK_VERSION = 'v1.2.0' }
    Check (($r.Code -eq 0) -and (Test-Path -LiteralPath (Join-Path $b 'ck.exe'))) 'takes a version with a leading v' $r.Out

    $c = Join-Path $work 'c'
    $r = Invoke-Install $c @{ CK_VERSION = '1.2.0'; CK_ARCH = 'arm64' }
    Check (($r.Code -eq 0) -and ((Read-Text (Join-Path $c 'ck.exe')) -eq 'ck 1.2.0 arm64')) 'installs the archive for windows/arm64' $r.Out

    $d = Join-Path $work 'd'
    $r = Invoke-Install $d @{ CK_VERSION = '9.9.9' }
    Check (($r.Code -ne 0) -and (-not (Test-Path -LiteralPath (Join-Path $d 'ck.exe'))) -and $r.Out.Contains('could not download')) 'fails on a version with no release' $r.Out

    # A zip file with the wrong content must not install.
    $sums = Join-Path $work 'releases/download/v1.2.0/checksums.txt'
    $good = Read-Text $sums
    [System.IO.File]::WriteAllText($sums, ($good -replace '(?m)^[0-9a-f]{4}', '0000'))
    $e = Join-Path $work 'e'
    $r = Invoke-Install $e @{ CK_VERSION = '1.2.0' }
    Check (($r.Code -ne 0) -and (-not (Test-Path -LiteralPath (Join-Path $e 'ck.exe'))) -and $r.Out.Contains('does not match')) 'fails, and installs nothing, when the checksum does not match' $r.Out
    [System.IO.File]::WriteAllText($sums, $good)

    $f = Join-Path $work 'f'
    $r = Invoke-Install $f @{ CK_VERSION = '1.2.0'; CK_OS = 'linux' }
    Check (($r.Code -ne 0) -and $r.Out.Contains('no build for linux')) 'fails on an OS with no build' $r.Out

    $g = Join-Path $work 'g'
    $r = Invoke-Install $g @{ CK_VERSION = '1.2.0'; CK_ARCH = 'riscv64' }
    Check (($r.Code -ne 0) -and $r.Out.Contains('no build for riscv64')) 'fails on an arch with no build' $r.Out

    New-Release '1.3.0' 'amd64' @{ 'LICENSE' = 'MIT' }
    $h = Join-Path $work 'h'
    $r = Invoke-Install $h @{ CK_VERSION = '1.3.0' }
    Check (($r.Code -ne 0) -and (-not (Test-Path -LiteralPath (Join-Path $h 'ck.exe'))) -and $r.Out.Contains('holds no ck.exe')) 'fails when the archive has no ck.exe' $r.Out

    # A file:// URL has no redirect, so a releases/latest that is not a tag
    # shows the error for a missing release.
    [System.IO.File]::WriteAllText((Join-Path $work 'releases/latest'), '')
    $i = Join-Path $work 'i'
    $r = Invoke-Install $i
    Check (($r.Code -ne 0) -and $r.Out.Contains('found no release')) 'fails when it finds no latest release' $r.Out

    # An upgrade over a ck.exe that exists: the old file moves aside.
    $j = Join-Path $work 'j'
    New-Item -ItemType Directory -Path $j | Out-Null
    [System.IO.File]::WriteAllText((Join-Path $j 'ck.exe'), 'old binary')
    $r = Invoke-Install $j @{ CK_VERSION = '1.2.0' }
    Check (($r.Code -eq 0) -and ((Read-Text (Join-Path $j 'ck.exe')) -eq 'ck 1.2.0') -and ((Read-Text (Join-Path $j 'ck.exe.old')) -eq 'old binary')) 'replaces an installed ck.exe and keeps the old one as ck.exe.old' $r.Out

    # The question about the shell. CK_TTY stands in for the console. The
    # fake ck.exe is a text file, so it cannot run: on yes, the script must
    # try it, say that it failed, and still end well.
    [System.IO.File]::WriteAllText((Join-Path $work 'tty-yes'), "y`n")
    [System.IO.File]::WriteAllText((Join-Path $work 'tty-no'), "n`n")
    [System.IO.File]::WriteAllText((Join-Path $work 'tty-enter'), "`n")

    $m = Join-Path $work 'm'
    $r = Invoke-Install $m @{ CK_VERSION = '1.2.0'; CK_TTY = (Join-Path $work 'tty-yes') }
    Check (($r.Code -eq 0) -and $r.Out.Contains('Load ck in your shell? [Y/n]') -and $r.Out.Contains('ck shell install failed')) 'asks to load ck in the shell, tries ck shell install --yes on yes, and survives a failure' $r.Out

    $m2 = Join-Path $work 'm2'
    $r = Invoke-Install $m2 @{ CK_VERSION = '1.2.0'; CK_TTY = (Join-Path $work 'tty-enter') }
    Check (($r.Code -eq 0) -and $r.Out.Contains('ck shell install failed')) 'takes an empty answer as yes' $r.Out

    $n = Join-Path $work 'n'
    $r = Invoke-Install $n @{ CK_VERSION = '1.2.0'; CK_TTY = (Join-Path $work 'tty-no') }
    Check (($r.Code -eq 0) -and (-not $r.Out.Contains('ck shell install failed')) -and $r.Out.Contains('Load ck in your shell later with: ck shell install')) 'runs nothing on no, and prints the command' $r.Out

    $o = Join-Path $work 'o'
    $r = Invoke-Install $o @{ CK_VERSION = '1.2.0' }
    Check (($r.Code -eq 0) -and $r.Out.Contains('no console') -and $r.Out.Contains('ck shell install') -and (Test-Path -LiteralPath (Join-Path $o 'ck.exe'))) 'with no console, skips the question, prints the hint, and still installs' $r.Out

    $p = Join-Path $work 'p'
    $r = Invoke-Install $p @{ CK_VERSION = '1.2.0'; CK_TTY = (Join-Path $work 'tty-yes'); CK_NO_MODIFY_RC = '1' }
    Check (($r.Code -eq 0) -and (-not $r.Out.Contains('Load ck in your shell? [Y/n]')) -and (-not $r.Out.Contains('ck shell install failed'))) 'CK_NO_MODIFY_RC=1 skips the question' $r.Out

    $q = Join-Path $work 'q'
    $r = Invoke-Install $q @{ CK_VERSION = '1.2.0'; CK_TTY = (Join-Path $work 'tty-yes') } @('--no-modify-rc')
    Check (($r.Code -eq 0) -and (-not $r.Out.Contains('Load ck in your shell? [Y/n]')) -and (-not $r.Out.Contains('ck shell install failed'))) '--no-modify-rc skips the question' $r.Out

    # The latest release, from the redirect of an HTTP server.
    Remove-Item -LiteralPath (Join-Path $work 'releases/latest') -Force
    $server = Start-FakeServer 'v1.2.0'
    try {
        $k = Join-Path $work 'k'
        $r = Invoke-Install $k @{ CK_BASE_URL = "http://127.0.0.1:$($server.Port)/releases" }
        Check (($r.Code -eq 0) -and ((Read-Text (Join-Path $k 'ck.exe')) -eq 'ck 1.2.0')) 'finds the latest release from the redirect of releases/latest' $r.Out
    } finally {
        Stop-FakeServer $server
    }

    # The PATH text. The registry is never touched by the tests, so the
    # function that builds the text is read from the script and run alone.
    $tokens = $null
    $errors = $null
    $ast = [System.Management.Automation.Language.Parser]::ParseFile($install, [ref]$tokens, [ref]$errors)
    $fn = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq 'Get-PathWithDir' }, $true) | Select-Object -First 1
    Invoke-Expression $fn.Extent.Text
    Check ((Get-PathWithDir 'C:\a;C:\b' 'C:\ck\bin') -ceq 'C:\a;C:\b;C:\ck\bin') 'adds the folder to a PATH' ''
    Check ((Get-PathWithDir 'C:\a;C:\ck\bin\' 'C:\ck\bin') -ceq 'C:\a;C:\ck\bin\') 'keeps a PATH that has the folder with a trailing backslash' ''
    Check ((Get-PathWithDir 'C:\a;C:\CK\BIN' 'C:\ck\bin') -ceq 'C:\a;C:\CK\BIN') 'ignores the case of the folder' ''
    Check ((Get-PathWithDir '' 'C:\ck\bin') -ceq 'C:\ck\bin') 'adds the folder to an empty PATH' ''
    Check ((Get-PathWithDir 'C:\a;' 'C:\ck\bin') -ceq 'C:\a;C:\ck\bin') 'adds no empty entry' ''
} finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "  Tests: $($script:pass + $script:fail)  PASS: $($script:pass)  FAIL: $($script:fail)"
if ($script:fail -ne 0) { exit 1 }
