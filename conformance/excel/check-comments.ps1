param(
    [Parameter(Mandatory = $true)][string]$Manifest
)

$ErrorActionPreference = 'Stop'
$logPattern = Join-Path $env:TEMP 'error*.xml'
$Manifest = (Resolve-Path $Manifest).Path
$folder = Split-Path $Manifest
$fixtures = Get-Content -Raw -Encoding UTF8 $Manifest | ConvertFrom-Json
$excel = New-Object -ComObject Excel.Application
$excel.Visible = $false
$excel.DisplayAlerts = $false
$failures = 0

try {
    foreach ($fixture in $fixtures) {
        $file = Join-Path $folder $fixture.file
        $before = @(Get-ChildItem $logPattern -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
        $problems = @()
        $checked = 0
        $total = 0
        $widest = 0
        $highest = 0
        $book = $null
        $watch = [Diagnostics.Stopwatch]::StartNew()
        try {
            $book = $excel.Workbooks.Open($file, 0, $true)
        } catch {
            $problems += "Open failed: $($_.Exception.Message)"
        }
        $seconds = [Math]::Round($watch.Elapsed.TotalSeconds, 1)
        if ($null -ne $book) {
            try {
                foreach ($expectedSheet in @($fixture.sheets)) {
                    $sheet = $book.Worksheets.Item($expectedSheet.sheet)
                    $count = $sheet.Comments.Count
                    $total += $count
                    if ($count -ne $expectedSheet.count) { $problems += "$($expectedSheet.sheet) has $count comments, expected $($expectedSheet.count)" }
                    foreach ($expected in @($expectedSheet.comments)) {
                        $label = "$($expectedSheet.sheet)!$($expected.address)"
                        $note = $sheet.Range($expected.address).Comment
                        if ($null -eq $note) { $problems += "$label has no comment"; continue }
                        $checked++
                        $text = $note.Text()
                        if ($text -cne $expected.text) { $problems += "$label has the text '$text', expected '$($expected.text)'" }
                        if ("$($note.Author)" -cne $expected.author) { $problems += "$label has the author '$($note.Author)', expected '$($expected.author)'" }
                        if ($note.Visible -ne $expected.visible) { $problems += "$label has visible $($note.Visible), expected $($expected.visible)" }
                        if ($note.Parent.Address($false, $false) -ne $expected.address) { $problems += "$label is on $($note.Parent.Address($false, $false))" }
                        $width = [Math]::Abs($note.Shape.Width - 0.75 * $expected.width)
                        $height = [Math]::Abs($note.Shape.Height - 0.75 * $expected.height)
                        $widest = [Math]::Max($widest, $width)
                        $highest = [Math]::Max($highest, $height)
                        if ($width -gt 1.5 -or $height -gt 1.5) { $problems += "$label has the size $($note.Shape.Width) x $($note.Shape.Height) points, expected $(0.75 * $expected.width) x $(0.75 * $expected.height)" }
                    }
                }
            } catch {
                $problems += "Check failed: $($_.Exception.Message) at line $($_.InvocationInfo.ScriptLineNumber)"
            }
            $book.Close($false)
        }
        $after = @(Get-ChildItem $logPattern -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
        $repairs = @($after | Where-Object { $before -notcontains $_ })
        if ($repairs.Count -gt 0) { $problems += "repair logs: $($repairs -join ', ')" }
        $summary = "$($fixture.file): $total comments, $checked checked, open $seconds s, size off by $widest x $highest points at most"
        if ($problems.Count -eq 0) { "OK     $summary" } else { "FAIL   $summary ($($problems.Count) problems)"; $failures++; $problems | Select-Object -First 20 | ForEach-Object { "  $_" } }
    }
} finally {
    $excel.Quit()
    [void][Runtime.InteropServices.Marshal]::ReleaseComObject($excel)
}
"$($fixtures.Count) files, $failures with problems"
if ($failures -gt 0) { exit 1 }
