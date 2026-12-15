param(
    [Parameter(Mandatory = $true)][string]$Manifest,
    [Parameter(Mandatory = $true)][string]$PngFolder
)

$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force $PngFolder | Out-Null
$logPattern = Join-Path $env:TEMP 'error*.xml'
$fixtures = Get-Content -Raw $Manifest | ConvertFrom-Json
$excel = New-Object -ComObject Excel.Application
$excel.Visible = $false
$excel.DisplayAlerts = $false
$failures = 0
try {
    foreach ($fixture in $fixtures) {
        $name = [IO.Path]::GetFileNameWithoutExtension($fixture.file)
        $before = @(Get-ChildItem $logPattern -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
        $problems = @()
        $lines = @()
        try {
            $book = $excel.Workbooks.Open($fixture.file, 0, $true)
            $sheet = $book.Worksheets.Item([int]$fixture.sheet)
            $count = $sheet.ChartObjects().Count
            $expected = @($fixture.charts).Count
            if ($count -ne $expected) { $problems += "ChartObjects $count, expected $expected" }
            for ($index = 1; $index -le [Math]::Min($count, $expected); $index++) {
                $chart = $sheet.ChartObjects($index).Chart
                $want = $fixture.charts[$index - 1]
                $type = $chart.ChartType
                $series = $chart.SeriesCollection().Count
                $points = $chart.SeriesCollection(1).Points().Count
                $lines += "  chart ${index}: type $type, series $series, points $points, formula $($chart.SeriesCollection(1).Formula)"
                if ($type -ne $want.type) { $problems += "chart $index type $type, expected $($want.type)" }
                if ($series -ne $want.series) { $problems += "chart $index series $series, expected $($want.series)" }
                if ($points -ne $want.points) { $problems += "chart $index points $points, expected $($want.points)" }
                $chart.Export((Join-Path $PngFolder "$name-$index.png"), 'PNG') | Out-Null
            }
            $book.Close($false)
        } catch {
            $problems += "Open or read failed: $($_.Exception.Message)"
        }
        $after = @(Get-ChildItem $logPattern -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
        $repairs = @($after | Where-Object { $before -notcontains $_ })
        if ($repairs.Count -gt 0) { $problems += "repair logs: $($repairs -join ', ')" }
        if ($problems.Count -eq 0) { "OK    $name" } else { "FAIL  $name"; $failures++; $problems | ForEach-Object { "  $_" } }
        $lines
    }
} finally {
    $excel.Quit()
    [void][Runtime.InteropServices.Marshal]::ReleaseComObject($excel)
}
if ($failures -gt 0) { exit 1 }
