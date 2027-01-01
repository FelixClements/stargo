<#
Runs the app on a Windows server as a service with Postgres, without Docker.
In PowerShell as administrator, start each command with: powershell -ExecutionPolicy Bypass -File

  .\server.ps1 install                       Install, or update to the version in this folder
  .\server.ps1 install anyway                The same for an older version that refuses the database
  .\server.ps1 iis app.example.com           Let IIS pass visitors of this domain to the app
  & "$env:ProgramFiles\myapp\server.ps1" backup            Make a backup now. This also happens every day
  & "$env:ProgramFiles\myapp\server.ps1" restore <file>    Replace all data with a backup
  & "$env:ProgramFiles\myapp\server.ps1" other-place [<ID>]   Show the backups in the other place, or restore one
#>
#Requires -RunAsAdministrator
param(
  [Parameter(Mandatory)][ValidateSet('install', 'iis', 'backup', 'restore', 'other-place')][string]$Command,
  [string]$Target,
  [switch]$Yes
)
$ErrorActionPreference = 'Stop'

$name = 'myapp'
$folder = "$env:ProgramFiles\$name"
# Postgres accepts this without quotes, also when the app is called my-app or order.
$database = ($name -replace '-', '_') + '_db'
$app = "$folder\app.exe"
# The passwords of the owner and backup roles are in this file, which only administrators can read.
$passwords = "$folder\pgpass"

# Runs a program and stops when it fails. PowerShell does not do that by itself.
function Invoke-Program([string]$Program, [string[]]$Arguments) {
  & $Program @Arguments
  if ($LASTEXITCODE) { throw "$(Split-Path -Leaf $Program) failed with code $LASTEXITCODE" }
}

function Get-PostgresProgram([string]$Program) {
  $service = Get-CimInstance Win32_Service -Filter "Name LIKE 'postgresql%'" | Sort-Object Name | Select-Object -Last 1
  if (-not $service) { throw 'Postgres is missing. Install it from https://www.postgresql.org/download/windows/' }
  $folderOfService = Split-Path ([regex]::Match($service.PathName, '^"?(.+?\.exe)').Groups[1].Value)
  Join-Path $folderOfService "$Program.exe"
}

# Lets the Postgres programs and `app migrate` connect with the passwords in the file.
function Use-Passwords {
  Remove-Item Env:PGPASSWORD -ErrorAction SilentlyContinue
  $env:PGPASSFILE = $passwords
  $env:PGHOST = '127.0.0.1'
  $env:PGPORT = (Get-Content $passwords -TotalCount 1).Split(':')[1]
}

# restic encrypts everything before it leaves this server. Only administrators can read its settings, and
# no other program gets them.
function Invoke-Restic([string[]]$Arguments) {
  $settings = (Get-Content "$folder\backup.env") -match '^\w+='
  try {
    foreach ($line in $settings) { $key, $value = $line -split '=', 2; Set-Item "Env:$key" $value }
    $env:RESTIC_CACHE_DIR = "$folder\restic-cache"
    Invoke-Program restic.exe $Arguments
  } finally {
    foreach ($line in $settings) { Remove-Item "Env:$(($line -split '=')[0])" -ErrorAction SilentlyContinue }
  }
}

function Get-Setting([string]$Key, [string]$File) {
  "$((Get-Content "$folder\$File") -match "^$Key=" -replace "^$Key=" | Select-Object -Last 1)".Trim()
}

function New-BackupSettings {
  Set-Content "$folder\backup.env" @'
# Another place for the backups: storage that works like S3, or a server with rest-server of restic.
# This needs the program restic.exe in C:\Windows\System32: https://github.com/restic/restic/releases
#   s3:https://s3.example.com/my-backups   or   rest:https://name:password@backup.example.com/my-app
# A backup is encrypted with RESTIC_PASSWORD before it leaves this server. Choose a long one.
# KEEP THESE SETTINGS IN YOUR PASSWORD MANAGER TOO. Without this password nobody can ever open the backups.
# Everything after = counts, so do not put quotes around it.
RESTIC_REPOSITORY=
RESTIC_PASSWORD=
AWS_ACCESS_KEY_ID=
AWS_SECRET_ACCESS_KEY=
AWS_DEFAULT_REGION=
'@
}

function New-Password {
  $bytes = New-Object byte[] 24
  [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
  -join ($bytes | ForEach-Object { $_.ToString('x2') })
}

function New-Database {
  $psql = Get-PostgresProgram psql
  if (-not $env:PGPASSWORD) {
    $secret = Read-Host 'Password of the Postgres user "postgres"' -AsSecureString
    $env:PGPASSWORD = (New-Object Net.NetworkCredential('', $secret)).Password
  }
  $env:PGHOST = '127.0.0.1'
  $port = Invoke-Program $psql @('-U', 'postgres', '-Atqc', 'SHOW port')
  $owner, $appPassword, $backup = (New-Password), (New-Password), (New-Password)
  # Through standard input, so that the passwords are not visible in the list of processes.
  @"
BEGIN;
CREATE ROLE ${database}_owner LOGIN CREATEDB PASSWORD '$owner';
CREATE ROLE ${database}_app LOGIN PASSWORD '$appPassword';
CREATE ROLE ${database}_backup LOGIN BYPASSRLS PASSWORD '$backup';
GRANT pg_read_all_data TO ${database}_backup;
COMMIT;
CREATE DATABASE $database OWNER ${database}_owner;
"@ | & $psql -U postgres -q -v ON_ERROR_STOP=1
  if ($LASTEXITCODE) { throw 'The database could not be created.' }
  $settings = @"
# Settings of the app. After a change: Restart-Service $name
ADDR=127.0.0.1:8080
# How the last backup went. The app sends an alert when it does not begin with "ok".
BACKUP_STATUS=$folder\last-backup
# IIS on this computer may tell the app the address of the visitor.
TRUSTED_PROXIES=127.0.0.1/32 ::1/128
DATABASE_URL=postgres://${database}_app:$appPassword@127.0.0.1:$port/$database


"@
  [IO.File]::WriteAllText("$folder\app.env", $settings + [IO.File]::ReadAllText("$PSScriptRoot\settings.env.example"))
  [IO.File]::WriteAllText($passwords, "127.0.0.1:${port}:*:${database}_owner:$owner`n127.0.0.1:${port}:*:${database}_backup:$backup`n")
}

function Update-Database([string]$Program, [string[]]$Anyway = @()) {
  $env:MIGRATE_DATABASE_URL = "postgres://${database}_owner@127.0.0.1:$env:PGPORT/$database"
  Invoke-Program $Program (@('migrate') + $Anyway)
}

function Wait-UntilReady {
  foreach ($attempt in 1..30) {
    & $app health | Out-Null
    if (-not $LASTEXITCODE) { return }
    Start-Sleep 1
  }
  Get-Content "$folder\logs\app.log" -Tail 20 | Write-Host
  throw 'The app does not answer. The last lines of its log are above.'
}

# Puts the version in this folder in use.
function Start-Version([string]$From) {
  $running = (Get-CimInstance Win32_Service -Filter "Name='$name'").ProcessId
  Stop-Service $name
  # The service has stopped a moment before its program, which Windows cannot replace until then.
  if ($running) { Wait-Process -Id $running -Timeout 60 -ErrorAction SilentlyContinue }
  Copy-Item "$From\app.exe", "$From\server.ps1" $folder -Force
  Invoke-Program icacls @($app, '/grant:r', "NT SERVICE\${name}:(RX)", '/q') | Out-Null
  Start-Service $name
  Wait-UntilReady
}

function Install-App {
  if ($PSScriptRoot -eq $folder) { throw 'Run this from the folder of the version that you downloaded.' }
  Get-PostgresProgram psql | Out-Null
  New-Item -ItemType Directory -Force $folder, "$folder\logs", "$folder\files", "$folder\backups", "$folder\new", "$folder\before" | Out-Null
  # Only administrators (S-1-5-32-544) and Windows itself (S-1-5-18).
  Invoke-Program icacls @($folder, '/inheritance:r', '/grant:r', '*S-1-5-32-544:(OI)(CI)F', '*S-1-5-18:(OI)(CI)F', '/q') | Out-Null
  if (-not (Test-Path "$folder\backup.env")) { New-BackupSettings }
  if (-not (Test-Path "$folder\last-backup")) { Set-Content "$folder\last-backup" 'ok, the first backup is being made' }
  if (-not (Test-Path $passwords)) {
    New-Database
    Write-Host "The database is ready. Now fill in $folder\app.env and run this command again."
    return
  }
  # The running version stays in use when one of these steps fails.
  Use-Passwords
  $old = Test-Path $app
  if ($old) { Backup-Database }
  Copy-Item "$PSScriptRoot\app.exe", "$PSScriptRoot\server.ps1" "$folder\new" -Force
  Copy-Item "$folder\new\app.exe" "$folder\app.new.exe" -Force # next to its settings
  try { Update-Database "$folder\app.new.exe" @($Target | Where-Object { $_ }) }
  catch { throw 'The migrations did not work, so the programs stay as they were. The log above says what did change in the database.' }
  Remove-Item "$folder\app.new.exe"

  if ($old) { Copy-Item $app, "$folder\server.ps1" "$folder\before" -Force }
  if (-not (Get-Service $name -ErrorAction SilentlyContinue)) {
    New-Service $name -BinaryPathName "`"$app`" serve" -StartupType Automatic -DependsOn (Get-Service postgresql* | Sort-Object Name | Select-Object -Last 1).Name | Out-Null
    # An account of its own, without a password and with access only to what it is given.
    Invoke-Program sc.exe @('config', $name, 'obj=', "NT SERVICE\$name") | Out-Null
    Invoke-Program sc.exe @('failure', $name, 'reset=', '86400', 'actions=', 'restart/2000') | Out-Null
    Invoke-Program sc.exe @('failureflag', $name, '1') | Out-Null
  }
  # The app can read its program and settings, and write only its log and the files that people add.
  Invoke-Program icacls @($folder, '/grant:r', "NT SERVICE\${name}:(RX)", '/q') | Out-Null
  Invoke-Program icacls @("$folder\app.env", '/grant:r', "NT SERVICE\${name}:(R)", '/q') | Out-Null
  Invoke-Program icacls @("$folder\last-backup", '/grant:r', "NT SERVICE\${name}:(R)", '/q') | Out-Null
  Invoke-Program icacls @("$folder\logs", '/grant:r', "NT SERVICE\${name}:(OI)(CI)M", '/q') | Out-Null
  Invoke-Program icacls @("$folder\files", '/grant:r', "NT SERVICE\${name}:(OI)(CI)M", '/q') | Out-Null

  $run = New-ScheduledTaskAction -Execute powershell.exe -Argument "-NoProfile -ExecutionPolicy Bypass -File `"$folder\server.ps1`" backup"
  # StartWhenAvailable: catch up when the server was off at that time.
  Register-ScheduledTask "$name backup" -Action $run -Trigger (New-ScheduledTaskTrigger -Daily -At 3am) `
    -Settings (New-ScheduledTaskSettingsSet -StartWhenAvailable) -User 'S-1-5-18' -RunLevel Highest -Force | Out-Null
  try { Start-Version "$folder\new" } catch {
    if (-not $old) { throw }
    Write-Host "$_"
    Start-Version "$folder\before"
    # The new version can have changed the database already. This says what the old one may miss.
    Update-Database $app @('anyway')
    throw 'The new version does not start, so the old one is back. Try the app now, above all when there is a line "this version starts anyway" above.'
  }
  # Before, there was no database yet.
  if (-not $old) { Backup-Database }
  Write-Host 'The app runs at 127.0.0.1:8080, for the web server on this computer.'
}

# Copies files that people added. They never change, so each one is copied once, for all backups together.
# A copy gets the time of the last backup that needs it. What somebody deleted in the last two days ends
# with .gone, and the database in this backup can still know it.
function Copy-Files([string]$From, [string]$To) {
  New-Item -ItemType Directory -Force $To | Out-Null
  Get-ChildItem $From -File -Exclude *.part -Recurse | ForEach-Object {
    $copy = "$To\$($_.Name -replace '\.gone$')"
    if (-not (Test-Path $copy)) {
      Copy-Item $_.FullName "$copy.part"
      Move-Item "$copy.part" $copy
    }
    (Get-Item $copy).LastWriteTime = Get-Date
  }
}

# The app reads this file, and sends an alert when it does not begin with "ok".
function Backup-Database {
  # Never two at the same time: the second one waits.
  New-Item -ItemType Directory -Force "$folder\backups" | Out-Null
  while (-not $lock) { try { $lock = [IO.File]::Open("$folder\backups\.lock", 'OpenOrCreate', 'ReadWrite', 'None') } catch [IO.IOException] { Start-Sleep 1 } }
  try {
    $file = New-Backup
    # When the clock is or was wrong, the oldest backup can be the newest one. Then nothing may be removed.
    $later = Get-Dumps | Select-Object -Last 1 | Where-Object Name -ne (Split-Path -Leaf $file)
    if (-not $later) { Remove-OldBackups }
    $status = Copy-ToOtherPlace $file (-not $later)
    if ($later) { throw "the clock of the server is or was wrong, because there is a backup of a later time: $($later.Name). Until it is gone, no old backups are removed" }
    Set-Content "$folder\last-backup" $status
  } catch { Set-Content "$folder\last-backup" "$_"; throw } finally { $lock.Close() }
}

function Get-Dumps { Get-ChildItem "$folder\backups\*.dump" | Where-Object Name -match '^\d{4}-\d\d-\d\dT' | Sort-Object Name }

# Returns the file.
function New-Backup {
  $file = "$folder\backups\$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHHmmssZ')).dump"
  Invoke-Program (Get-PostgresProgram pg_dump) @('-U', "${database}_backup", '-d', $database, '--format=custom', "--file=$file.part") | Out-Null
  # After the database: then the files are at least those that it knows.
  Copy-Files "$folder\files" "$folder\backups\files"
  Move-Item "$file.part" $file -Force
  Write-Host "backup made: $file"
  $file
}

# Keeps the last 14 days that have a backup. It does not look at how old they are: after weeks without
# backups, the first new one would otherwise remove all others.
function Remove-OldBackups {
  $dumps = Get-Dumps
  $oldest = $dumps | ForEach-Object { $_.Name.Substring(0, 10) } | Sort-Object -Unique -Descending | Select-Object -First (Get-BackupDays) | Select-Object -Last 1
  $dumps | Where-Object { $_.Name.Substring(0, 10) -lt $oldest } | Remove-Item
  # A file has the time of the last backup that needs it. One that the app still has always stays.
  Get-ChildItem "$folder\backups\files" -File | Where-Object { $_.LastWriteTimeUtc -lt [DateTime]$oldest -and (Test-Path "$folder\files\$($_.Name)", "$folder\files\$($_.Name).gone") -notcontains $true } | Remove-Item
  Get-ChildItem "$folder\backups\*.part" | Where-Object LastWriteTime -lt (Get-Date).AddDays(-1) | Remove-Item
}

function Get-BackupDays {
  $days = Get-Setting BACKUP_DAYS app.env
  if ($days) { [int]$days } else { 14 }
}

# Returns what the app must know about it.
function Copy-ToOtherPlace([string]$File, [bool]$CleanUp) {
  if (-not (Get-Setting RESTIC_REPOSITORY backup.env)) { return 'ok, but only on this server' }
  $server = Get-Setting PUBLIC_URL app.env
  # It can be there already. A restic that was killed leaves a lock, which stops everything else until it is removed.
  try { Invoke-Restic @('init') 2>$null | Out-Null } catch { Invoke-Restic @('unlock', '--quiet') | Out-Null }
  # It cleans up in the same way, and only the backups of this database, which have the time when it was made.
  # So a new server, whose database is still empty, leaves those of the old one alone. After restoring one,
  # the database is the old one again.
  $sql = "SELECT to_char(min(tstamp), 'YYYY-MM-DD HH24:MI:SS.US') FROM goose_db_version"
  $made = Invoke-Program (Get-PostgresProgram psql) @('-U', "${database}_backup", '-d', $database, '-Atqc', $sql)
  Invoke-Restic @('backup', '--quiet', '--host', $server, '--tag', "database of $made", $File, "$folder\backups\files") | Out-Null
  if ($CleanUp) {
    Invoke-Restic @('forget', '--quiet', '--host', $server, '--tag', "database of $made", '--group-by', 'host', '--keep-within', "$(Get-BackupDays)d",
      '--keep-daily', "$(Get-BackupDays)", '--prune') | Out-Null
  }
  Write-Host 'backup copied to the other place'
  'ok'
}

function Restore-FromOtherPlace([string]$Id) {
  if (-not $Id) {
    Invoke-Restic @('snapshots')
    Write-Host "Look at the time and the size, because a new server also stores backups there. Then: server.ps1 other-place <ID>"
    return
  }
  $paths = (Invoke-Restic @('snapshots', '--json', $Id) | ConvertFrom-Json).paths
  $file = $paths | Where-Object { $_ -like '*.dump' }
  # restic keeps the drive as the first folder: /C/Program Files/...
  Invoke-Restic @('restore', '--quiet', "${Id}:/$("$folder\backups" -replace ':' -replace '\\', '/')", '--target', "$folder\backups")
  Restore-Database $file
}

function Restore-Database([string]$File) {
  if (-not $File) { throw 'Give the backup file: server.ps1 restore <file>' }
  $File = (Resolve-Path $File).Path
  if (-not $Yes -and (Read-Host "This replaces ALL current data with $File. Type yes to continue") -ne 'yes') { return }
  $psql, $restore = (Get-PostgresProgram psql), (Get-PostgresProgram pg_restore)
  $sql = @('-q', '-U', "${database}_owner", '-d', 'postgres', '-v', 'ON_ERROR_STOP=1')
  # Refuse an unreadable file before touching the current data.
  Invoke-Program $restore @('--list', $File) | Out-Null
  Stop-Service $name
  try {
    Invoke-Program $psql ($sql + @('-c', "DROP DATABASE IF EXISTS ${database}_restoring", '-c', "CREATE DATABASE ${database}_restoring"))
    Invoke-Program $restore @('-U', "${database}_owner", '-d', "${database}_restoring", '--no-owner', '--no-privileges', '--exit-on-error', $File)
    $files = "$(Split-Path $File)\files"
    if (Test-Path $files) { Copy-Files $files "$folder\files" } else { Write-Warning "There is no folder $files, so only the data is restored." }
    # Swap only after the backup was loaded completely. Both names change together or not at all.
    Invoke-Program $psql ($sql + @('-c', "DROP DATABASE IF EXISTS ${database}_before_restore", '-c',
        "ALTER DATABASE $database RENAME TO ${database}_before_restore; ALTER DATABASE ${database}_restoring RENAME TO $database"))
    # Also gives the app role its access again.
    Update-Database $app
  } finally {
    # Whatever happens, start the app again. After an error it still has the current data.
    Start-Service $name
  }
  Wait-UntilReady
  Write-Host "Restored $File. The replaced data is in the database ${database}_before_restore until the next restore."
}

function Install-Site([string]$Domain) {
  if (-not $Domain) { throw 'Give the domain: server.ps1 iis app.example.com' }
  if (-not (Get-Module -ListAvailable WebAdministration)) { throw 'IIS is missing. Install it with: Install-WindowsFeature Web-Server -IncludeManagementTools' }
  Import-Module WebAdministration
  $modules = (Get-WebGlobalModule).Name
  if ($modules -notcontains 'RewriteModule') { throw 'Install URL Rewrite: https://www.iis.net/downloads/microsoft/url-rewrite' }
  if ($modules -notcontains 'ApplicationRequestRouting') { throw 'Install Application Request Routing: https://www.iis.net/downloads/microsoft/application-request-routing' }
  # These two settings belong to the whole of IIS. The second one would send visitors
  # back to this server when the app sends them to the sign-in provider.
  $proxy = @{ PSPath = 'MACHINE/WEBROOT/APPHOST'; Filter = 'system.webServer/proxy' }
  Set-WebConfigurationProperty @proxy -Name enabled -Value $true
  Set-WebConfigurationProperty @proxy -Name reverseRewriteHostInResponseHeaders -Value $false
  $site = "$env:SystemDrive\inetpub\$name"
  New-Item -ItemType Directory -Force $site | Out-Null
  Copy-Item "$PSScriptRoot\web.config" $site -Force
  if (-not (Get-Website | Where-Object Name -eq $name)) {
    New-Website $name -HostHeader $Domain -Port 80 -PhysicalPath $site | Out-Null
  }
  Write-Host "IIS passes $Domain to the app. Now add an https binding with a certificate to the site $name."
}

switch ($Command) {
  'install' { Install-App }
  'iis' { Install-Site $Target }
  'backup' { Use-Passwords; Backup-Database }
  'restore' { Use-Passwords; Restore-Database $Target }
  'other-place' { Use-Passwords; Restore-FromOtherPlace $Target }
}
