# Creates local secrets without replacing existing files or displaying their contents.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$secretsDirectory = Join-Path $PSScriptRoot 'secrets'
[System.IO.Directory]::CreateDirectory($secretsDirectory) | Out-Null

# Restrict newly generated credentials to the current Windows account.
if ($env:OS -eq 'Windows_NT') {
    $sid = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    & icacls $secretsDirectory '/inheritance:r' '/grant:r' "*$($sid):(OI)(CI)F" | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Cannot restrict secret directory permissions.' }
}
$random = [System.Security.Cryptography.RandomNumberGenerator]::Create()
try {
    foreach ($name in @('jwt_secret', 'db_password')) {
        $path = Join-Path $secretsDirectory $name
        if (-not (Test-Path -LiteralPath $path)) {
            $bytes = New-Object byte[] 48
            $random.GetBytes($bytes)
            $value = [Convert]::ToBase64String($bytes)
            [System.IO.File]::WriteAllText($path, $value, [System.Text.UTF8Encoding]::new($false))
        }
    }
} finally {
    $random.Dispose()
}
$knownHostsPath = Join-Path $secretsDirectory 'known_hosts'
if (-not (Test-Path -LiteralPath $knownHostsPath)) {
    [System.IO.File]::WriteAllText($knownHostsPath, '', [System.Text.UTF8Encoding]::new($false))
}
Write-Host 'Local secrets are ready. Add verified SSH server keys to secrets/known_hosts before using apply.'
