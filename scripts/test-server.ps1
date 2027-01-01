<#
Installs a download on THIS computer with IIS in front, and checks everything.
Only for a throwaway machine with Postgres (password of its administrator in PGPASSWORD),
IIS, URL Rewrite, Application Request Routing and restic:
  .\scripts\test-server.ps1 bin\myapp-windows-amd64.tar.gz -Throwaway
#>
#Requires -RunAsAdministrator
param([Parameter(Mandatory)][string]$Download, [Parameter(Mandatory)][switch]$Throwaway)
$ErrorActionPreference = 'Stop'

$app = "$env:ProgramFiles\myapp"
$work = New-Item -ItemType Directory "$env:TEMP\test-$(Get-Random)"
tar -xzf $Download -C $work --strip-components=1

function Test-That([string]$Text, [scriptblock]$Check) {
  $problem = 'the check returned false'
  $ok = try { & $Check } catch { $problem = $_; $false }
  if ($ok) { Write-Host "ok      $Text"; return }
  Write-Host "FAILED  $Text ($problem)"
  Get-Content "$app\logs\app.log" -Tail 30 -ErrorAction SilentlyContinue | Write-Host
  exit 1
}
# The commands run in Windows PowerShell of their own, as an administrator would start them.
function Invoke-Server([string]$Script) {
  $arguments = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $Script) + $args
  $process = Start-Process powershell.exe -ArgumentList ($arguments | ForEach-Object { "`"$_`"" }) -NoNewWindow -Wait -PassThru
  $process.ExitCode -eq 0
}
function Get-Page([string]$Path, [string]$Format = '%{http_code}') {
  curl.exe -sk --resolve "app.example.com:443:$address" -H 'X-Forwarded-For: 1.2.3.4' -o NUL -w $Format "https://app.example.com$Path"
}
function Invoke-Sql([string]$Sql) {
  $url = (Get-Content "$app\app.env") -match '^DATABASE_URL=' -replace '^DATABASE_URL='
  & "$bin\psql.exe" $url -v ON_ERROR_STOP=1 -Atqc $Sql
}
function Invoke-OwnerSql([string[]]$Arguments) {
  $url = (Get-Content "$app\app.env") -match '^DATABASE_URL=' -replace '^DATABASE_URL=(.*)_app:[^@]*@', '${1}_owner@'
  $env:PGPASSFILE = "$app\pgpass"
  & "$bin\psql.exe" $url -v ON_ERROR_STOP=1 -Atq @Arguments
}
# What the app sees of the records of two teams: without a team, and with one.
function Test-OneTeam {
  (Invoke-Sql 'SELECT count(*) FROM test_records') -eq '0' -and
    (Invoke-Sql "BEGIN; SET LOCAL app.team_id = '00000000-0000-0000-0000-00000000000a'; SELECT count(*) FROM test_records") -eq '1'
}
function Wait-For([scriptblock]$Check) {
  foreach ($attempt in 1..20) { if (& $Check) { return $true }; Start-Sleep 1 }
  $false
}
function Get-Access([string]$Path) { (Get-Acl $Path).Access | ForEach-Object { "$($_.IdentityReference) $($_.FileSystemRights)" } }

$service = Get-CimInstance Win32_Service -Filter "Name LIKE 'postgresql%'" | Select-Object -Last 1
$bin = Split-Path ([regex]::Match($service.PathName, '^"?(.+?\.exe)').Groups[1].Value)
$address = (Get-NetIPAddress -AddressFamily IPv4 | Where-Object IPAddress -notlike '127.*' | Select-Object -First 1).IPAddress

# A sign-in provider that only tells where its sign-in page is.
New-Item -ItemType Directory "$work\provider\.well-known" | Out-Null
'{"issuer":"http://127.0.0.1:5556","authorization_endpoint":"https://sign-in.example.com/start","token_endpoint":"https://sign-in.example.com/token","jwks_uri":"https://sign-in.example.com/keys"}' |
  Set-Content "$work\provider\.well-known\openid-configuration"
$provider = Start-Process python -ArgumentList '-m', 'http.server', '5556', '--bind', '127.0.0.1', '--directory', "$work\provider" -PassThru -WindowStyle Hidden

try {
  Test-That 'first install makes the database' { Invoke-Server "$work\server.ps1" install }
  Remove-Item Env:PGPASSWORD
  (Get-Content "$app\app.env") -replace '^SIGN_IN=.*', 'SIGN_IN=both' -replace '^SMTP_HOST=.*', 'SMTP_HOST=mail.invalid' -replace '^SMTP_FROM=.*', 'SMTP_FROM=app@example.com' `
    -replace '^OIDC_ISSUER=.*', 'OIDC_ISSUER=http://127.0.0.1:5556' -replace '^(OIDC_CLIENT_\w+)=.*', '$1=test' | Set-Content "$app\app.env"
  Test-That 'second install starts the app' { Invoke-Server "$work\server.ps1" install }
  Test-That 'the first backup has the database' { [bool](& "$bin\pg_restore.exe" --list (Get-Item "$app\backups\*.dump").FullName | Select-String goose_db_version) }
  Test-That 'IIS is set up' { Invoke-Server "$work\server.ps1" iis app.example.com }
  Import-Module WebAdministration
  $certificate = New-SelfSignedCertificate -DnsName app.example.com -CertStoreLocation Cert:\LocalMachine\My
  New-WebBinding -Name myapp -Protocol https -Port 443 -HostHeader app.example.com -SslFlags 1
  (Get-WebBinding -Name myapp -Protocol https).AddSslCertificate($certificate.Thumbprint, 'My')

  Test-That 'IIS serves the frontend' { Wait-For { (Get-Page '/') -eq '200' } }
  Test-That 'API asks to sign in' { (Get-Page '/api/v1/me') -eq '401' }
  Test-That 'error answers come from the app' { (Get-Page '/api/v1/me' '%{content_type}') -eq 'application/problem+json' }
  Test-That 'sign-in goes to the provider' { (Get-Page '/auth/login' '%{redirect_url}') -like 'https://sign-in.example.com/start?*' }
  Test-That 'http goes to https' { (curl.exe -s --resolve "app.example.com:80:$address" -o NUL -w '%{redirect_url}' 'http://app.example.com/items?a=b') -eq 'https://app.example.com/items?a=b' }
  Get-Page '/from-outside' | Out-Null
  Test-That 'the app sees the address of the visitor' { [bool](Select-String -Path "$app\logs\app.log" -Pattern "from-outside.*`"ip`":`"$([regex]::Escape($address))`"") }
  Test-That 'only this computer can reach the app itself' { curl.exe -s -m 5 "http://${address}:8080/" | Out-Null; $LASTEXITCODE -ne 0 }

  Test-That 'app has its own account' { (Get-CimInstance Win32_Service -Filter "Name='myapp'").StartName -eq 'NT SERVICE\myapp' }
  Test-That 'only administrators can read the owner password' { (Get-Access "$app\pgpass").Count -eq 2 }
  Test-That 'only administrators can read the backups' { (Get-Access "$app\backups").Count -eq 2 }
  Test-That 'app can only read its program' { (Get-Access "$app\app.exe") -contains 'NT SERVICE\myapp ReadAndExecute, Synchronize' }
  Test-That 'other users cannot read the settings' { (Get-Access "$app\app.env").Count -eq 3 }
  Test-That 'a backup without files can be restored' { Invoke-Server "$app\server.ps1" restore (Get-Item "$app\backups\*.dump" | Select-Object -First 1).FullName -Yes }
  Test-That 'a record of each of two teams' { Invoke-OwnerSql '-f', "$PSScriptRoot\test-server.sql" | Out-Null; $LASTEXITCODE -eq 0 }
  Test-That 'an update lets the app use a new table' { Invoke-Server "$work\server.ps1" install }
  Test-That 'app role sees one team at a time' { Test-OneTeam }
  Test-That 'app role cannot change the schema' { Invoke-Sql 'CREATE TABLE x (y int)'; $LASTEXITCODE -ne 0 }
  Test-That 'the first administrator gets a link' { "$(& "$app\app.exe" admin create first@example.com)" -like '*https://app.example.com/link#*' }

  Stop-Process -Name app -Force
  Test-That 'app starts again after a crash' { Wait-For { (Get-Page '/api/v1/me') -eq '401' } }
  $file = "$app\files\00000000-0000-0000-0000-00000000000f"
  Set-Content $file, "$app\files\deleted.gone" 'text'
  Remove-Item "$app\backups\*" -Recurse
  Set-Content "$app\backups\files" 'where a folder must be'
  Test-That 'a backup that cannot copy the files has failed' { -not (Invoke-Server "$app\server.ps1" backup) }
  Test-That 'the app can read that it failed' { (Get-Access "$app\last-backup") -contains 'NT SERVICE\myapp Read, Synchronize' -and (Get-Content "$app\last-backup" -Raw).Trim() -ne 'ok' }
  Remove-Item "$app\backups\*"
  Start-ScheduledTask 'myapp backup'
  Test-That 'daily backup works' { Wait-For { Test-Path "$app\backups\*.dump" } }
  Test-That 'the app can read that it is only on this server' { Wait-For { (Get-Content "$app\last-backup") -eq 'ok, but only on this server' } }
  $backup = (Get-Item "$app\backups\*.dump").FullName
  Test-That 'a backup has what was just deleted' { Test-Path "$app\backups\files\deleted" }
  Invoke-OwnerSql '-c', 'DELETE FROM teams'
  Remove-Item $file
  [IO.File]::WriteAllBytes("$work\damaged.dump", [IO.File]::ReadAllBytes($backup)[0..1999])
  Test-That 'a damaged backup is refused' { -not (Invoke-Server "$app\server.ps1" restore "$work\damaged.dump" -Yes) }
  Test-That 'app works after a refused backup' { Wait-For { (Get-Page '/api/v1/me') -eq '401' } }
  Test-That 'restore works' { Invoke-Server "$app\server.ps1" restore $backup -Yes }
  Test-That 'data of both teams is back after restoring' { (Invoke-OwnerSql '-c', 'SELECT count(*) FROM test_records') -eq '2' }
  Test-That 'the file is back' { (Get-Content $file) -eq 'text' }
  Test-That 'the app can read and change its files' { (Get-Access $file) -contains 'NT SERVICE\myapp Modify, Synchronize' }
  Test-That 'other users cannot read the files' { (Get-Access $file).Count -eq 3 }
  Test-That 'app role still sees one team at a time' { Test-OneTeam }
  Test-That 'app works after restoring' { (Get-Page '/api/v1/me') -eq '401' }
  Test-That 'app role is still restricted' { Invoke-Sql 'CREATE TABLE x (y int)'; $LASTEXITCODE -ne 0 }

  # Another place is here a folder, which restic treats in the same way.
  (Get-Content "$app\backup.env") -replace '^RESTIC_REPOSITORY=.*', "RESTIC_REPOSITORY=$work\other-place" -replace '^RESTIC_PASSWORD=.*', 'RESTIC_PASSWORD=only$$the#owner knows' | Set-Content "$app\backup.env"
  Test-That 'only administrators can read the key of the other place' { (Get-Access "$app\backup.env").Count -eq 2 }
  Start-ScheduledTask 'myapp backup'
  Test-That 'a backup in another place works' { Wait-For { (Get-Content "$app\last-backup") -eq 'ok' } }
  Test-That 'the keys of the other place are gone after a backup' {
    powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "& '$app\server.ps1' backup | Out-Null; if (Test-Path Env:RESTIC_PASSWORD) { exit 1 }; exit 0"
    $LASTEXITCODE -eq 0
  }
  Test-That 'the other place cannot read it' { -not (Get-ChildItem "$work\other-place" -File -Recurse | Select-String -Pattern '^text', 'PGDMP' -List) }
  Get-Content "$app\backup.env" | Where-Object { $_ -match '^RESTIC_\w+=' } | ForEach-Object { $key, $value = $_ -split '=', 2; Set-Item "Env:$key" $value }
  $snapshot = (restic snapshots --json latest | ConvertFrom-Json).short_id
  Remove-Item "$app\backups" -Recurse
  Remove-Item $file
  Invoke-OwnerSql '-c', 'DELETE FROM teams'
  Test-That 'the other place shows its backups' { Invoke-Server "$app\server.ps1" other-place }
  Test-That 'a backup in another place can be restored' { Invoke-Server "$app\server.ps1" other-place $snapshot -Yes }
  Test-That 'its data is back' { (Invoke-OwnerSql '-c', 'SELECT count(*) FROM test_records') -eq '2' }
  Test-That 'its file is back' { (Get-Content $file) -eq 'text' }
  # After three weeks without backups, and with backups of another database. Then also after 14 days with one.
  function Get-Day([int]$Days) { [DateTime]::UtcNow.AddDays(-$Days).ToString('yyyy-MM-dd') }
  function New-OldBackup([int]$Days, [string]$Tag) {
    Set-Content "$app\backups\$(Get-Day $Days)T030000Z.dump", "$app\backups\files\of-$Days" 'old'
    (Get-Item "$app\backups\files\of-$Days").LastWriteTimeUtc = [DateTime]"$(Get-Day $Days) 03:00:01"
    restic backup --quiet --host https://app.example.com --tag $Tag --time "$(Get-Day $Days) 03:00:00" "$app\backups\$(Get-Day $Days)T030000Z.dump"
  }
  function Get-OldBackups([string]$Tag) { @(restic snapshots --compact --tag $Tag | Select-String ' 03:00:00 ').Count }
  $own = (restic snapshots --json latest | ConvertFrom-Json).tags | Select-Object -Last 1
  foreach ($days in 40, 30, 20) { New-OldBackup $days $own; New-OldBackup $days 'database of another server' }
  Test-That 'a backup works after weeks without one' { Invoke-Server "$app\server.ps1" backup }
  Test-That 'it leaves the old ones here' { (Test-Path "$app\backups\$(Get-Day 40)T030000Z.dump") -and (Test-Path "$app\backups\files\of-40") }
  Test-That 'it leaves the old ones in the other place' { (Get-OldBackups $own) -eq 3 }
  foreach ($days in 1..13) { New-OldBackup $days $own }
  # The clock of the server jumps back, to before the oldest of 14 backups.
  foreach ($day in 10..23) { Set-Content "$app\backups\2099-01-${day}T030000Z.dump" 'later' }
  $count = (Get-Item "$app\backups\*.dump").Count
  Test-That 'a backup with a clock that is wrong has failed' { -not (Invoke-Server "$app\server.ps1" backup) }
  Test-That 'the app can read why' { (Get-Content "$app\last-backup") -like 'the clock of the server*' }
  Test-That 'nothing is removed here' { (Get-Item "$app\backups\*.dump").Count -eq $count + 1 -and (Test-Path "$app\backups\files\$(Split-Path -Leaf $file)") }
  Test-That 'nothing is removed in the other place' { (Get-OldBackups $own) -eq 16 }
  Test-That 'the other place has the new backup' { "$((restic snapshots --json latest | ConvertFrom-Json).paths)" -notlike '*2099*' }
  Remove-Item "$app\backups\2099-*"
  Test-That 'a backup works after 14 days with one' { Invoke-Server "$app\server.ps1" backup }
  Test-That 'the older ones are gone here' { -not (Test-Path "$app\backups\$(Get-Day 20)T030000Z.dump") -and -not (Test-Path "$app\backups\files\of-20") -and (Test-Path "$app\backups\$(Get-Day 13)T030000Z.dump") -and (Test-Path "$app\backups\files\of-13") }
  Test-That 'the older ones are gone in the other place' { (Get-OldBackups $own) -eq 13 }
  Test-That 'those of another database are never gone' { (Get-OldBackups 'database of another server') -eq 3 }
  # A question to the database that fails is no reason to take this for another database.
  Invoke-OwnerSql '-c', 'ALTER TABLE goose_db_version RENAME TO gone'
  Test-That 'a backup that does not know its database has failed' { -not (Invoke-Server "$app\server.ps1" backup) }
  Invoke-OwnerSql '-c', 'ALTER TABLE gone RENAME TO goose_db_version'
  # As when the server goes off while restic cleans up: its lock stays there.
  $start = New-Object Diagnostics.ProcessStartInfo restic.exe, 'key passwd' -Property @{ UseShellExecute = $false; RedirectStandardInput = $true }
  $busy = [Diagnostics.Process]::Start($start)
  Test-That 'restic is busy' { Wait-For { Test-Path "$work\other-place\locks\*" } }
  # By name: Chocolatey has put a program in front of restic that starts the real one.
  taskkill.exe /F /IM restic.exe | Out-Null
  $busy.Dispose()
  Start-Sleep 2
  Test-That 'a lock that was left behind does not stop a backup' { Invoke-Server "$app\server.ps1" backup }
  Remove-Item Env:RESTIC_*

  # While something else makes a backup.
  $lock = [IO.File]::Open("$app\backups\.lock", 'OpenOrCreate', 'ReadWrite', 'None')
  $count = (Get-Item "$app\backups\*.dump*").Count
  $second = Start-Process powershell.exe -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', "`"$app\server.ps1`"", 'backup' -NoNewWindow -PassThru
  $null = $second.Handle # otherwise it has no ExitCode
  Start-Sleep 8
  Test-That 'a second backup waits for the first one' { -not $second.HasExited -and (Get-Item "$app\backups\*.dump*").Count -eq $count }
  $lock.Close()
  Test-That 'then it works' { $second.WaitForExit(120000) -and $second.ExitCode -eq 0 }

  $before = (Get-FileHash "$app\app.env", "$app\pgpass").Hash -join ' '
  Test-That 'update works' { Invoke-Server "$work\server.ps1" install }
  Test-That 'an update keeps the settings' { ((Get-FileHash "$app\app.env", "$app\pgpass").Hash -join ' ') -eq $before }
  Test-That 'data is still there after an update' { (Invoke-OwnerSql '-c', 'SELECT count(*) FROM test_records') -eq '2' }
  # A newer version that changes the database, and then does not start.
  $change = "INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true); COMMENT ON TABLE goose_db_version IS '99999 a table is gone'"
  New-Item -ItemType Directory "$work\newer" | Out-Null
  Get-ChildItem $work -File | Copy-Item -Destination "$work\newer"
  Remove-Item "$work\newer\app.exe"
  Add-Type -OutputAssembly "$work\newer\app.exe" -OutputType ConsoleApplication -TypeDefinition 'class App { static int Main(string[] words) { return words[0] == "migrate" ? 0 : 1; } }'
  Invoke-OwnerSql '-c', $change
  Test-That 'a version that does not start is refused' { -not (Invoke-Server "$work\newer\server.ps1" install) }
  Test-That 'the version before it is back' { (Get-Page '/api/v1/me') -eq '401' -and (Get-FileHash "$app\app.exe").Hash -eq (Get-FileHash "$work\app.exe").Hash }
  Test-That 'it may start again' { Invoke-Server "$work\server.ps1" install }
  # As if a newer version has been here.
  Invoke-OwnerSql '-c', $change
  Test-That 'an older version refuses a database that it may not know' { -not (Invoke-Server "$work\server.ps1" install) }
  Test-That 'the version that was there still runs' { (Get-Page '/api/v1/me') -eq '401' }
  Test-That 'going back anyway works' { Invoke-Server "$work\server.ps1" install anyway }
  Test-That 'the older version runs' { (Get-Page '/api/v1/me') -eq '401' }
  Copy-Item "$env:SystemRoot\System32\where.exe" "$work\app.exe" -Force
  Test-That 'a version that cannot start is refused' { -not (Invoke-Server "$work\server.ps1" install) }
  Test-That 'the old version still runs' { (Get-Page '/api/v1/me') -eq '401' }
} finally {
  Stop-Process $provider -ErrorAction SilentlyContinue
}
