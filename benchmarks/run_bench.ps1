# Benchmark orchestrator: Go / Bun / Node / Python on identical endpoints.
# Usage: pwsh benchmarks/run_bench.ps1   (run from the repo root)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)
$runDir = Join-Path 'benchmarks' 'run'
New-Item -ItemType Directory -Path $runDir -Force | Out-Null
Get-ChildItem $runDir -Filter 'bench_*' -ErrorAction SilentlyContinue | Remove-Item -Force

$env:Path += ';C:\Program Files\Go\bin'
Write-Host '== building go-server and loadgen =='
go build -o (Join-Path $runDir 'go-server.exe') ./benchmarks/servers/go-server
go build -o (Join-Path $runDir 'go-server-tuned.exe') ./benchmarks/servers/go-server-tuned
go build -o (Join-Path $runDir 'loadgen.exe') ./benchmarks/loadgen
$loadgen = Join-Path $runDir 'loadgen.exe'

$bunExe = (Get-ChildItem "$env:LOCALAPPDATA\Microsoft\WinGet\Packages\Oven-sh.Bun_*\bun-windows-x64\bun.exe" | Select-Object -First 1).FullName

function Wait-Port([int]$port, [int]$timeoutMs) {
    $sw = [System.Diagnostics.Stopwatch]::StartNew()
    while ($sw.ElapsedMilliseconds -lt $timeoutMs) {
        try {
            $client = [System.Net.Sockets.TcpClient]::new()
            $task = $client.ConnectAsync('127.0.0.1', $port)
            if ($task.Wait(200) -and $client.Connected) { $client.Close(); return $sw.ElapsedMilliseconds }
            $client.Close()
        } catch {}
        Start-Sleep -Milliseconds 10
    }
    return -1
}

function RSSMB($procId) {
    $p = Get-Process -Id $procId -ErrorAction SilentlyContinue
    if ($p) { return [math]::Round($p.WorkingSet64 / 1MB, 1) }
    return -1
}

function Run-Bench([string]$name, [string]$exe, [string[]]$args_, [int]$port) {
    Write-Host "== $name (port $port) =="
    $proc = Start-Process -FilePath $exe -ArgumentList $args_ -PassThru -WindowStyle Hidden
    $startup = Wait-Port $port 60000
    if ($startup -lt 0) { Write-Host "$name FAILED TO START"; Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue; return }
    Start-Sleep -Milliseconds 800
    $idle = RSSMB $proc.Id
    $result = & $loadgen -url "http://127.0.0.1:$port" -c 64 -d 10s -w 2s
    $busy = RSSMB $proc.Id
    Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
    Write-Host ("RESULT {0} startup_ms={1} idle_rss_mb={2} busy_rss_mb={3} {4}" -f $name, $startup, $idle, $busy, $result)
}

Run-Bench 'go' (Join-Path $runDir 'go-server.exe') @('-port', '5101', '-db', 'benchmarks/run/bench_go.db') 5101

Run-Bench 'go-tuned' (Join-Path $runDir 'go-server-tuned.exe') @('-port', '5111', '-db', 'benchmarks/run/bench_go_tuned.db') 5111

$env:PORT = '5102'; $env:DB_FILE = 'benchmarks/run/bench_bun.db'
Run-Bench 'bun' $bunExe @('run', 'benchmarks/servers/bun-server.ts') 5102

$env:PORT = '5103'; $env:DB_FILE = 'benchmarks/run/bench_node.db'
Run-Bench 'node' (Get-Command node).Source @('benchmarks/servers/node-server.mjs') 5103

$env:PORT = '5104'; $env:DB_FILE = 'benchmarks/run/bench_py.db'
Run-Bench 'python-flask' (Get-Command python).Source @('benchmarks/servers/py-server.py') 5104
Remove-Item Env:PORT, Env:DB_FILE -ErrorAction SilentlyContinue

Write-Host '== artifact sizes =='
foreach ($f in @((Join-Path $runDir 'go-server.exe'), $bunExe, (Get-Command node).Source, (Get-Command python).Source)) {
    $size = [math]::Round((Get-Item $f).Length / 1MB, 1)
    Write-Host ("SIZE {0} = {1} MB" -f $f, $size)
}
Write-Host 'DONE'
