param(
    [string]$BaseUrl = 'http://localhost:8080',
    [int]$RedisDB = 0
)
$ErrorActionPreference = 'Stop'
function Invoke-Redis {
    param([string[]]$RedisArguments)
    docker compose exec -T redis sh -c 'if [ -n "$REDIS_PASSWORD" ]; then export REDISCLI_AUTH="$REDIS_PASSWORD"; else unset REDISCLI_AUTH; fi; exec redis-cli "$@"' sh @RedisArguments
    if ($LASTEXITCODE -ne 0) { throw 'Redis command failed' }
}
$email = 'redis-demo-' + [Guid]::NewGuid().ToString('N') + '@example.com'
$password = [Guid]::NewGuid().ToString('N')
$credentials = @{email=$email; password=$password} | ConvertTo-Json
$auth = Invoke-RestMethod "$BaseUrl/auth/register" -Method Post -ContentType 'application/json' -Body $credentials
$headers = @{Authorization="Bearer $($auth.access_token)"}
# Decode only the subject for displaying Redis keys; the API verifies the JWT itself.
$payload = $auth.access_token.Split('.')[1].Replace('-', '+').Replace('_', '/')
$payload = $payload.PadRight($payload.Length + (4 - $payload.Length % 4) % 4, '=')
$user = ([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($payload)) | ConvertFrom-Json).sub

Write-Output "Demo user_id=$user (separate generated account)"
$null = Invoke-RestMethod "$BaseUrl/api/budgets" -Method Post -Headers $headers -ContentType 'application/json' -Body '{"category":"food","limit":1000}'
1..2 | ForEach-Object {
    $budgets = @(Invoke-RestMethod "$BaseUrl/api/budgets" -Headers $headers)
    Write-Output "ListBudgets call $_ : food limit=$($budgets[0].limit)"
}
$null = Invoke-RestMethod "$BaseUrl/api/transactions" -Method Post -Headers $headers -ContentType 'application/json' -Body '{"amount":125,"category":"food","description":"Redis demo","date":"2026-01-10"}'
$reportUrl = "$BaseUrl/api/reports/summary?from=2026-01-01&to=2026-01-31"
1..2 | ForEach-Object {
    $report = Invoke-RestMethod $reportUrl -Headers $headers
    Write-Output "Report call $_ : total=$($report.grand_total), budget_percent=$($report.categories[0].budget_percent)"
}
$null = Invoke-RestMethod "$BaseUrl/api/budgets" -Method Post -Headers $headers -ContentType 'application/json' -Body '{"category":"food","limit":2000}'
$budgets = @(Invoke-RestMethod "$BaseUrl/api/budgets" -Headers $headers)
$report = Invoke-RestMethod $reportUrl -Headers $headers
if ($budgets[0].limit -ne 2000 -or $report.categories[0].budget_percent -ne 6.25) { throw 'Cache invalidation check failed' }
Write-Output "After SetBudget: limit=$($budgets[0].limit), budget_percent=$($report.categories[0].budget_percent)"

# Only inspect this demo user's keys; do not delete data or expose credentials.
foreach ($pattern in @("budgets:all:${user}:*", "report:summary:${user}:*")) {
    $keys = @(Invoke-Redis -RedisArguments @('-n', [string]$RedisDB, '--scan', '--pattern', $pattern))
    if ($LASTEXITCODE -ne 0) { throw 'Redis key inspection failed' }
    foreach ($key in $keys) {
        $ttl = Invoke-Redis -RedisArguments @('-n', [string]$RedisDB, 'TTL', $key)
        if ($LASTEXITCODE -ne 0) { throw 'Redis TTL inspection failed' }
        Write-Output "Redis key=$key TTL=$ttl seconds"
    }
}
Write-Output 'Ledger cache logs:'
docker compose logs --since 2m --no-color ledger | Select-String "user=$user\b"
if ($LASTEXITCODE -ne 0) { throw 'Ledger log inspection failed' }
