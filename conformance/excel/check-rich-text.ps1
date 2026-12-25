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

$underlines = @{ none = -4142; single = 2; double = -4119 }

function ConvertTo-Hex($color) {
    $value = [int]$color
    '#{0:X2}{1:X2}{2:X2}' -f ($value -band 0xFF), (($value -shr 8) -band 0xFF), (($value -shr 16) -band 0xFF)
}

function Test-Font($cell, $part, $label) {
    # For more than 255 characters, Excel gives a wrong color.
    $font = $cell.Characters($part.start, [Math]::Min($part.length, 255)).Font
    $found = @()
    $actual = @{
        name = $font.Name; size = $font.Size; color = ConvertTo-Hex $font.Color; bold = $font.Bold; italic = $font.Italic
        underline = $font.Underline; strike = $font.Strikethrough; superscript = $font.Superscript; subscript = $font.Subscript
    }
    foreach ($setting in 'name', 'size', 'color', 'bold', 'italic', 'underline', 'strike', 'superscript', 'subscript') {
        $expected = if ($setting -eq 'underline') { $underlines[$part.underline] } else { $part.$setting }
        if ("$($actual[$setting])" -ne "$expected") { $found += "$label at $($part.start) has $setting $($actual[$setting]), expected $expected" }
    }
    $found
}

try {
    foreach ($fixture in $fixtures) {
        $file = Join-Path $folder $fixture.file
        $before = @(Get-ChildItem $logPattern -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
        $problems = @()
        $parts = 0
        $book = $null
        try {
            $book = $excel.Workbooks.Open($file, 0, $true)
        } catch {
            $problems += "Open failed: $($_.Exception.Message)"
        }
        if ($null -ne $book) {
            try {
                foreach ($expected in @($fixture.cells)) {
                    $cell = $book.Worksheets.Item($expected.sheet).Range($expected.address)
                    $label = "$($expected.sheet)!$($expected.address)"
                    if ("$($cell.Value2)" -cne $expected.text) {
                        $problems += "$label has the text '$($cell.Value2)' ($("$($cell.Value2)".Length)), expected '$($expected.text)' ($($expected.text.Length))"
                        continue
                    }
                    $all = @($expected.parts)
                    for ($index = 0; $index -lt $all.Count; $index++) {
                        # Excel takes about 0.1 s for each part, so a cell with very many parts gets a sample of them.
                        if ($all.Count -gt 40 -and $index -ge 8 -and $index -lt $all.Count - 8 -and $index % 61 -ne 0) { continue }
                        $problems += @(Test-Font $cell $all[$index] $label)
                        $parts++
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
        if ($problems.Count -eq 0) { "OK     $($fixture.file) ($(@($fixture.cells).Count) cells, $parts parts)" } else { "FAIL   $($fixture.file) ($($problems.Count) problems)"; $failures++; $problems | Select-Object -First 20 | ForEach-Object { "  $_" } }
    }
} finally {
    $excel.Quit()
    [void][Runtime.InteropServices.Marshal]::ReleaseComObject($excel)
}
"$($fixtures.Count) files, $failures with problems"
if ($failures -gt 0) { exit 1 }
