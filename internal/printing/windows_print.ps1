$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8

function Get-PaperName([object]$size) {
    $name = [string]$size
    switch -Regex ($name) {
        '^ISOA4' { return 'A4' }
        '^ISOA3' { return 'A3' }
        '^NorthAmericaLetter' { return 'Letter' }
        '^NorthAmericaLegal' { return 'Legal' }
    }
    return ''
}

function Get-PrinterCapabilities([System.Printing.PrintQueue]$queue) {
    $papers = New-Object System.Collections.Generic.List[string]
    $colors = New-Object System.Collections.Generic.List[string]
    $duplex = New-Object System.Collections.Generic.List[string]
    try {
        $capabilities = $queue.GetPrintCapabilities($queue.DefaultPrintTicket)
        foreach ($size in @($capabilities.PageMediaSizeCapability)) {
            $paper = Get-PaperName $size.PageMediaSizeName
            if ($paper -and -not $papers.Contains($paper)) {
                [void]$papers.Add($paper)
            }
        }
        foreach ($mode in @($capabilities.OutputColorCapability)) {
            switch ([string]$mode) {
                'Color' {
                    if (-not $colors.Contains('color')) { [void]$colors.Add('color') }
                }
                'Grayscale' {
                    if (-not $colors.Contains('monochrome')) { [void]$colors.Add('monochrome') }
                }
                'Monochrome' {
                    if (-not $colors.Contains('monochrome')) { [void]$colors.Add('monochrome') }
                }
            }
        }
        foreach ($mode in @($capabilities.DuplexingCapability)) {
            switch ([string]$mode) {
                'OneSided' {
                    if (-not $duplex.Contains('simplex')) { [void]$duplex.Add('simplex') }
                }
                'TwoSidedLongEdge' {
                    if (-not $duplex.Contains('long-edge')) { [void]$duplex.Add('long-edge') }
                }
                'TwoSidedShortEdge' {
                    if (-not $duplex.Contains('short-edge')) { [void]$duplex.Add('short-edge') }
                }
            }
        }
    } catch {
        # Some v4 and virtual drivers do not expose PrintCapabilities. The
        # conservative defaults remain usable and are validated again when a
        # job is submitted.
    }
    if ($papers.Count -eq 0) {
        @('A4', 'A3', 'Letter') | ForEach-Object { [void]$papers.Add($_) }
    }
    if ($colors.Count -eq 0) {
        @('color', 'monochrome') | ForEach-Object { [void]$colors.Add($_) }
    }
    if ($duplex.Count -eq 0) {
        @('simplex', 'long-edge', 'short-edge') | ForEach-Object { [void]$duplex.Add($_) }
    }
    return [pscustomobject]@{
        papers = @($papers)
        colors = @($colors)
        duplex = @($duplex)
        orientations = @('portrait', 'landscape')
    }
}

function Write-PrinterCatalog {
    Add-Type -AssemblyName System.Printing
    $server = New-Object System.Printing.LocalPrintServer
    try {
        $default = [string](Get-CimInstance Win32_Printer -ErrorAction SilentlyContinue |
            Where-Object { $_.Default } | Select-Object -First 1 -ExpandProperty Name)
        $rows = New-Object System.Collections.ArrayList
        foreach ($printer in @(Get-Printer)) {
            $queue = $null
            try {
                $queue = $server.GetPrintQueue([string]$printer.Name)
            } catch {
            }
            if ($null -eq $queue) {
                continue
            }
            $capabilities = Get-PrinterCapabilities $queue
            $status = [string]$printer.PrinterStatus
            [void]$rows.Add([pscustomobject]@{
                id = [string]$printer.Name
                name = [string]$printer.Name
                available = (-not [bool]$printer.WorkOffline) -and
                    $status -notin @('Error', 'NotAvailable', 'Offline')
                default = ([string]$printer.Name -eq $default)
                status = $status
                papers = @($capabilities.papers)
                colors = @($capabilities.colors)
                duplex = @($capabilities.duplex)
                orientations = @($capabilities.orientations)
            })
            $queue.Dispose()
        }
        ConvertTo-Json -InputObject @($rows) -Depth 6 -Compress
    } finally {
        $server.Dispose()
    }
}

function Initialize-PdfTypes {
    Add-Type -AssemblyName System.Runtime.WindowsRuntime
    $null = [Windows.Storage.StorageFile, Windows.Storage, ContentType = WindowsRuntime]
    $null = [Windows.Data.Pdf.PdfDocument, Windows.Data.Pdf, ContentType = WindowsRuntime]
    $null = [Windows.Data.Pdf.PdfPageRenderOptions, Windows.Data.Pdf, ContentType = WindowsRuntime]
    $null = [Windows.Storage.Streams.InMemoryRandomAccessStream, Windows.Storage.Streams, ContentType = WindowsRuntime]
    $null = [Windows.Storage.Streams.DataReader, Windows.Storage.Streams, ContentType = WindowsRuntime]
    $script:AsTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() |
        Where-Object {
            $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and
            $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1'
        })[0]
    $script:AsTaskAction = ([System.WindowsRuntimeSystemExtensions].GetMethods() |
        Where-Object {
            $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and
            $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction'
        })[0]
    if ($null -eq $script:AsTaskGeneric -or $null -eq $script:AsTaskAction) {
        throw 'Windows PDF runtime is unavailable.'
    }
}

function Wait-WinRt($operation, [Type]$resultType, [int]$timeoutMs = 60000) {
    $method = $script:AsTaskGeneric.MakeGenericMethod($resultType)
    $task = $method.Invoke($null, @($operation))
    try {
        if (-not $task.Wait($timeoutMs)) {
            throw 'Windows PDF 处理超时。'
        }
    } catch {
        if ($null -ne $_.Exception.InnerException) {
            throw $_.Exception.InnerException
        }
        throw
    }
    return $task.Result
}

function Wait-WinRtAction($operation, [int]$timeoutMs = 60000) {
    $task = $script:AsTaskAction.Invoke($null, @($operation))
    try {
        if (-not $task.Wait($timeoutMs)) {
            throw 'Windows PDF 页面渲染超时。'
        }
    } catch {
        if ($null -ne $_.Exception.InnerException) {
            throw $_.Exception.InnerException
        }
        throw
    }
}

function Open-Pdf([string]$path) {
    $file = Wait-WinRt ([Windows.Storage.StorageFile]::GetFileFromPathAsync($path)) ([Windows.Storage.StorageFile])
    return Wait-WinRt ([Windows.Data.Pdf.PdfDocument]::LoadFromFileAsync($file)) ([Windows.Data.Pdf.PdfDocument])
}

function Get-SelectedPages([string]$value, [int]$count) {
    $value = ($value -replace '\s', '')
    if ([string]::IsNullOrEmpty($value)) {
        return @(1..$count)
    }
    $selected = New-Object System.Collections.Generic.List[int]
    foreach ($part in $value.Split(',')) {
        $limits = $part.Split('-')
        $first = 0
        $last = 0
        if (-not [int]::TryParse($limits[0], [ref]$first)) {
            throw '页码范围格式无效。'
        }
        $last = $first
        if ($limits.Count -eq 2 -and -not [int]::TryParse($limits[1], [ref]$last)) {
            throw '页码范围格式无效。'
        }
        if ($first -lt 1 -or $last -lt $first -or $last -gt $count) {
            throw "页码范围超出文档页数（共 $count 页）。"
        }
        for ($page = $first; $page -le $last; $page++) {
            if (-not $selected.Contains($page)) {
                [void]$selected.Add($page)
            }
        }
    }
    if ($selected.Count -eq 0) {
        throw '没有可打印的页面。'
    }
    return @($selected)
}

function Get-EdgePath {
    $candidates = @(
        (Join-Path ${env:ProgramFiles(x86)} 'Microsoft\Edge\Application\msedge.exe'),
        (Join-Path $env:ProgramFiles 'Microsoft\Edge\Application\msedge.exe'),
        (Join-Path $env:LOCALAPPDATA 'Microsoft\Edge\Application\msedge.exe')
    )
    foreach ($candidate in $candidates) {
        if ($candidate -and (Test-Path -LiteralPath $candidate -PathType Leaf)) {
            return $candidate
        }
    }
    return $null
}

function Format-WindowsCommandArgument([string]$value) {
    if ([string]::IsNullOrEmpty($value)) {
        return '""'
    }
    if ($value -notmatch '[\s"]') {
        return $value
    }
    $sb = New-Object System.Text.StringBuilder
    [void]$sb.Append('"')
    $backslashes = 0
    for ($i = 0; $i -lt $value.Length; $i++) {
        $ch = $value[$i]
        if ($ch -eq '\') {
            $backslashes++
            continue
        }
        if ($ch -eq '"') {
            [void]$sb.Append('\', $backslashes * 2 + 1)
            [void]$sb.Append('"')
            $backslashes = 0
            continue
        }
        if ($backslashes -gt 0) {
            [void]$sb.Append('\', $backslashes)
            $backslashes = 0
        }
        [void]$sb.Append($ch)
    }
    if ($backslashes -gt 0) {
        [void]$sb.Append('\', $backslashes * 2)
    }
    [void]$sb.Append('"')
    return $sb.ToString()
}

function Convert-DocumentToPdf([string]$source, [string]$destination, [string]$profile) {
    $edge = Get-EdgePath
    if ($null -eq $edge) {
        throw '此文件需要 Microsoft Edge 转换为可打印页面，但系统未找到 Edge。'
    }
    $url = ([System.Uri]::new($source)).AbsoluteUri
    $arguments = @(
        '--headless',
        '--disable-gpu',
        '--no-pdf-header-footer',
        "--user-data-dir=$profile",
        "--print-to-pdf=$destination",
        $url
    )
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $edge
    $psi.Arguments = (($arguments | ForEach-Object { Format-WindowsCommandArgument $_ }) -join ' ')
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $proc = New-Object System.Diagnostics.Process
    $proc.StartInfo = $psi
    try {
        if (-not $proc.Start()) {
            throw '无法启动 Microsoft Edge 转换文档。'
        }
        $stdoutTask = $proc.StandardOutput.ReadToEndAsync()
        $stderrTask = $proc.StandardError.ReadToEndAsync()
        if (-not $proc.WaitForExit(60000)) {
            try { & taskkill.exe /T /F /PID $proc.Id 2>$null | Out-Null } catch {}
            try { if (-not $proc.HasExited) { $proc.Kill() } } catch {}
            try { $proc.WaitForExit(5000) | Out-Null } catch {}
            throw 'Microsoft Edge 转换文档超时。'
        }
        try { [void]$stdoutTask.Wait(2000) } catch {}
        try { [void]$stderrTask.Wait(2000) } catch {}
        if ($proc.ExitCode -ne 0 -or -not (Test-Path -LiteralPath $destination -PathType Leaf)) {
            throw 'Microsoft Edge 无法将此文件转换为可打印页面。'
        }
    } finally {
        $proc.Dispose()
    }
}

function Save-PdfPage([object]$document, [uint32]$index, [string]$destination) {
    $page = $document.GetPage($index)
    $stream = $null
    $reader = $null
    try {
        $options = [Windows.Data.Pdf.PdfPageRenderOptions]::new()
        $size = $page.Size
        $options.DestinationWidth = [uint32][Math]::Max(600, [Math]::Min(10000, $size.Width * 200 / 72))
        $options.DestinationHeight = [uint32][Math]::Max(600, [Math]::Min(10000, $size.Height * 200 / 72))
        $stream = [Windows.Storage.Streams.InMemoryRandomAccessStream]::new()
        Wait-WinRtAction ($page.RenderToStreamAsync($stream, $options))
        $length = [uint32]$stream.Size
        $reader = [Windows.Storage.Streams.DataReader]::new($stream.GetInputStreamAt(0))
        Wait-WinRt ($reader.LoadAsync($length)) ([uint32]) | Out-Null
        $bytes = New-Object byte[] $length
        $reader.ReadBytes($bytes)
        [System.IO.File]::WriteAllBytes($destination, $bytes)
    } finally {
        if ($null -ne $reader) { $reader.Dispose() }
        if ($null -ne $stream) { $stream.Dispose() }
        $page.Dispose()
    }
}

function Save-RasterPage([string]$source, [string]$destination) {
    Add-Type -AssemblyName System.Drawing
    $image = [System.Drawing.Image]::FromFile($source)
    try {
        $width = $image.Width
        $height = $image.Height
        $bitmap = $null
        $graphics = $null
        try {
            $bitmap = New-Object System.Drawing.Bitmap $width, $height,
                ([System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
            $graphics = [System.Drawing.Graphics]::FromImage($bitmap)
            $graphics.Clear([System.Drawing.Color]::White)
            $graphics.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
            $graphics.DrawImage($image, 0, 0, $width, $height)
            $bitmap.Save($destination, [System.Drawing.Imaging.ImageFormat]::Png)
        } finally {
            if ($null -ne $graphics) { $graphics.Dispose() }
            if ($null -ne $bitmap) { $bitmap.Dispose() }
        }
    } finally {
        $image.Dispose()
    }
}

function Select-PaperSize([System.Drawing.Printing.PrinterSettings]$settings, [string]$paper) {
    $targetKind = switch ($paper) {
        'A3' { [System.Drawing.Printing.PaperKind]::A3 }
        'Letter' { [System.Drawing.Printing.PaperKind]::Letter }
        'Legal' { [System.Drawing.Printing.PaperKind]::Legal }
        default { [System.Drawing.Printing.PaperKind]::A4 }
    }
    foreach ($size in $settings.PaperSizes) {
        if ($size.Kind -eq $targetKind) {
            return $size
        }
    }
    foreach ($size in $settings.PaperSizes) {
        if ($size.PaperName -match ("(?i)\b" + [regex]::Escape($paper) + "\b")) {
            return $size
        }
    }
    return $null
}

function Submit-PrintDocument(
    [string]$printer,
    [string[]]$images,
    [string]$paper,
    [string]$orientation,
    [string]$color,
    [string]$duplex,
    [int]$copies,
    [string]$documentName
) {
    Add-Type -AssemblyName System.Drawing
    $doc = New-Object System.Drawing.Printing.PrintDocument
    try {
        $doc.PrinterSettings.PrinterName = $printer
        if (-not $doc.PrinterSettings.IsValid) {
            throw "打印机「$printer」不可用或驱动无效。"
        }
        $doc.DocumentName = $documentName
        $doc.PrintController = New-Object System.Drawing.Printing.StandardPrintController
        $doc.PrinterSettings.Copies = [int16]$copies
        if ($doc.PrinterSettings.CanDuplex) {
            switch ($duplex) {
                'long-edge' { $doc.PrinterSettings.Duplex = [System.Drawing.Printing.Duplex]::Vertical }
                'short-edge' { $doc.PrinterSettings.Duplex = [System.Drawing.Printing.Duplex]::Horizontal }
                default { $doc.PrinterSettings.Duplex = [System.Drawing.Printing.Duplex]::Simplex }
            }
        }
        $doc.DefaultPageSettings.Landscape = ($orientation -eq 'landscape')
        if ($color -eq 'color' -and $doc.PrinterSettings.SupportsColor) {
            $doc.DefaultPageSettings.Color = $true
        } elseif ($color -eq 'monochrome') {
            $doc.DefaultPageSettings.Color = $false
        }
        $paperSize = Select-PaperSize $doc.PrinterSettings $paper
        if ($null -ne $paperSize) {
            $doc.DefaultPageSettings.PaperSize = $paperSize
        }

        $script:printDocumentPages = @($images)
        $script:printDocumentIndex = 0
        $handler = [System.Drawing.Printing.PrintPageEventHandler]{
            param($sender, $e)
            $idx = $script:printDocumentIndex
            $imgPath = $script:printDocumentPages[$idx]
            $img = [System.Drawing.Image]::FromFile($imgPath)
            try {
                $bounds = $e.PageBounds
                $scaleX = $bounds.Width / [double]$img.Width
                $scaleY = $bounds.Height / [double]$img.Height
                $scale = [Math]::Min($scaleX, $scaleY)
                $drawW = [float]($img.Width * $scale)
                $drawH = [float]($img.Height * $scale)
                $drawX = [float]($bounds.Left + ($bounds.Width - $drawW) / 2.0)
                $drawY = [float]($bounds.Top + ($bounds.Height - $drawH) / 2.0)
                $e.Graphics.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
                $e.Graphics.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::HighQuality
                $e.Graphics.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
                $e.Graphics.DrawImage($img, $drawX, $drawY, $drawW, $drawH)
            } finally {
                $img.Dispose()
            }
            $script:printDocumentIndex = $idx + 1
            $e.HasMorePages = ($script:printDocumentIndex -lt $script:printDocumentPages.Count)
        }
        $doc.add_PrintPage($handler)
        try {
            $doc.Print()
        } finally {
            $doc.remove_PrintPage($handler)
        }
    } finally {
        $doc.Dispose()
    }
}

function Find-SpoolerJobID([string]$printer, [string]$documentName) {
    Add-Type -AssemblyName System.Printing
    $server = New-Object System.Printing.LocalPrintServer
    $queue = $null
    try {
        $queue = $server.GetPrintQueue($printer)
        for ($attempt = 0; $attempt -lt 3; $attempt++) {
            $queue.Refresh()
            foreach ($job in @($queue.GetPrintJobInfoCollection())) {
                try {
                    if ([string]$job.Name -eq $documentName) {
                        return [string]$job.JobIdentifier
                    }
                } finally {
                    $job.Dispose()
                }
            }
            if ($queue.IsInError -or $queue.IsOffline) {
                throw '打印机当前离线或处于错误状态，无法确认打印任务已提交。'
            }
            if ($attempt -lt 2) {
                Start-Sleep -Milliseconds 150
            }
        }
        return ''
    } finally {
        if ($null -ne $queue) { $queue.Dispose() }
        $server.Dispose()
    }
}

function Resolve-PrintServiceEventRecord(
    [int]$eventID,
    [xml]$xml,
    [string]$printer,
    [int]$jobID,
    [string]$docPrefix
) {
    if ($null -eq $xml -or $null -eq $xml.Event -or $null -eq $xml.Event.UserData) {
        return $null
    }
    $param = $xml.Event.UserData.FirstChild
    if ($null -eq $param) {
        return $null
    }
    $evParam1 = [string]$param.Param1
    switch ($eventID) {
        307 {
            # Microsoft-Windows-PrintService/Operational:
            # Document %1 (JobID), %2 owned by %3 on %4 was printed on %5 (Printer) through port %6.
            if ($evParam1 -ne [string]$jobID) { return $null }
            $evPrinter = [string]$param.Param5
            if (-not [string]::IsNullOrWhiteSpace($printer) -and $evPrinter -ne $printer) { return $null }
            return 'completed'
        }
        310 {
            # Microsoft-Windows-PrintService/Operational:
            # Document %1 (JobID), %2 owned by %3 was deleted on %4 (Printer).
            if ($evParam1 -ne [string]$jobID) { return $null }
            $evPrinter = [string]$param.Param4
            if (-not [string]::IsNullOrWhiteSpace($printer) -and $evPrinter -ne $printer) { return $null }
            return 'failed'
        }
        372 {
            # Microsoft-Windows-PrintService/Admin:
            # The document %1 (DocumentName), owned by %2, failed to print on printer %3 (Printer).
            $matchedJob = ($evParam1 -eq [string]$jobID) -or (
                -not [string]::IsNullOrWhiteSpace($docPrefix) -and
                $evParam1.StartsWith($docPrefix, [System.StringComparison]::OrdinalIgnoreCase)
            )
            if (-not $matchedJob) { return $null }
            $evPrinter = [string]$param.Param3
            if (-not [string]::IsNullOrWhiteSpace($printer) -and $evPrinter -ne $printer) { return $null }
            return 'failed'
        }
        default {
            # Event 308 (Document paused) and other non-terminal events are ignored.
            return $null
        }
    }
}

function New-PrintDocumentName([string]$sourcePath) {
    $baseName = [System.IO.Path]::GetFileNameWithoutExtension($sourcePath)
    # Only embed GoIM's opaque 32-hex job ID (from print-jobs/<jobID>.<ext>);
    # never expose arbitrary user filenames in the Windows spooler or event log.
    if ($baseName -match '^[0-9a-fA-F]{32}$') {
        return 'GoIM ' + $baseName.ToLowerInvariant() + ' ' + [Guid]::NewGuid().ToString('N').Substring(0, 8)
    }
    return 'GoIM ' + [Guid]::NewGuid().ToString('N')
}

function Get-PrintServiceEventOutcome([string]$printer, [int]$jobID, [string]$docPrefix, [string]$sinceRaw) {
    $sinceUtc = (Get-Date).ToUniversalTime().AddMinutes(-15)
    if (-not [string]::IsNullOrWhiteSpace($sinceRaw)) {
        try {
            $parsed = [DateTimeOffset]::Parse($sinceRaw, [System.Globalization.CultureInfo]::InvariantCulture)
            $sinceUtc = $parsed.UtcDateTime
        } catch {
        }
    }
    $sinceIso = $sinceUtc.ToString('yyyy-MM-ddTHH:mm:ss.fffffffZ', [System.Globalization.CultureInfo]::InvariantCulture)
    $queries = @(
        @{
            LogName   = 'Microsoft-Windows-PrintService/Admin'
            XPath     = "*[System[(EventID=372) and TimeCreated[@SystemTime>='$sinceIso']]]"
            MaxEvents = 2000
        },
        @{
            LogName   = 'Microsoft-Windows-PrintService/Operational'
            XPath     = "*[System[(EventID=307 or EventID=310) and TimeCreated[@SystemTime>='$sinceIso']] and UserData/*[Param1='$jobID']]"
            MaxEvents = 200
        }
    )
    $bestOutcome = $null
    $bestTime = [DateTime]::SpecifyKind([DateTime]::MinValue, [DateTimeKind]::Utc)
    foreach ($query in $queries) {
        try {
            $log = Get-WinEvent -ListLog $query.LogName -ErrorAction SilentlyContinue
            if ($null -eq $log -or -not $log.IsEnabled) {
                continue
            }
            $events = Get-WinEvent -LogName $query.LogName -FilterXPath $query.XPath -MaxEvents $query.MaxEvents -ErrorAction SilentlyContinue
            foreach ($ev in @($events)) {
                $outcome = Resolve-PrintServiceEventRecord ([int]$ev.Id) ([xml]$ev.ToXml()) $printer $jobID $docPrefix
                if ([string]::IsNullOrWhiteSpace($outcome)) { continue }
                $evTime = $ev.TimeCreated.ToUniversalTime()
                if ($null -eq $bestOutcome -or $evTime -gt $bestTime -or ($evTime -eq $bestTime -and $outcome -eq 'failed')) {
                    $bestOutcome = $outcome
                    $bestTime = $evTime
                }
            }
        } catch {
        }
    }
    return $bestOutcome
}

function Remove-TempDirectoryWithRetry([string]$dir) {
    if ([string]::IsNullOrWhiteSpace($dir)) { return }
    for ($attempt = 0; $attempt -lt 3; $attempt++) {
        if (-not (Test-Path -LiteralPath $dir)) { return }
        Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue
        if (-not (Test-Path -LiteralPath $dir)) { return }
        Start-Sleep -Milliseconds 150
    }
}

function Submit-PrintJob {
    $printer = [string]$env:GOIM_PRINT_PRINTER
    $source = [string]$env:GOIM_PRINT_FILE
    $paper = [string]$env:GOIM_PRINT_PAPER
    $orientation = [string]$env:GOIM_PRINT_ORIENTATION
    $duplex = [string]$env:GOIM_PRINT_DUPLEX
    $color = [string]$env:GOIM_PRINT_COLOR
    $range = [string]$env:GOIM_PRINT_RANGE
    $copies = [int]$env:GOIM_PRINT_COPIES
    if ([string]::IsNullOrWhiteSpace($printer)) {
        throw 'No printer selected.'
    }
    if (-not (Test-Path -LiteralPath $source -PathType Leaf)) {
        throw 'The selected file is no longer available.'
    }
    if ($copies -lt 1 -or $copies -gt 999) {
        throw '打印份数需在 1 到 999 之间。'
    }
    $printerInfo = Get-Printer -Name $printer -ErrorAction Stop
    $portName = [string]$printerInfo.PortName
    if ($portName -match '^(?i)(PORTPROMPT|FILE):') {
        throw "此打印机（$portName）需要交互式保存对话框，不支持后台静默打印，请选择实体打印机。"
    }
    $source = (Resolve-Path -LiteralPath $source).Path
    $extension = [System.IO.Path]::GetExtension($source).ToLowerInvariant()
    $landscape = $orientation -eq 'landscape'
    $working = Join-Path ([System.IO.Path]::GetTempPath()) (
        'GoIM-Print-' + [Guid]::NewGuid().ToString('N'))
    [System.IO.Directory]::CreateDirectory($working) | Out-Null
    $jobID = $null
    try {
        $pages = New-Object System.Collections.Generic.List[string]
        switch ($extension) {
            '.pdf' {
                Initialize-PdfTypes
                $document = Open-Pdf $source
                $selected = @(Get-SelectedPages $range ([int]$document.PageCount))
                $number = 1
                foreach ($pageNumber in $selected) {
                    $output = Join-Path $working ('page-{0:D4}.png' -f $number)
                    Save-PdfPage $document ([uint32]($pageNumber - 1)) $output
                    [void]$pages.Add($output)
                    $number++
                }
            }
            '.txt' {
                Initialize-PdfTypes
                $pdf = Join-Path $working 'document.pdf'
                Convert-DocumentToPdf $source $pdf (Join-Path $working 'edge-profile')
                $document = Open-Pdf $pdf
                $selected = @(Get-SelectedPages $range ([int]$document.PageCount))
                $number = 1
                foreach ($pageNumber in $selected) {
                    $output = Join-Path $working ('page-{0:D4}.png' -f $number)
                    Save-PdfPage $document ([uint32]($pageNumber - 1)) $output
                    [void]$pages.Add($output)
                    $number++
                }
            }
            { $_ -in @('.png', '.jpg', '.jpeg', '.bmp', '.gif', '.tif', '.tiff') } {
                $selected = @(Get-SelectedPages $range 1)
                if ($selected.Count -ne 1 -or $selected[0] -ne 1) {
                    throw '此图片只有 1 页，页码范围只能为 1。'
                }
                $output = Join-Path $working 'page-0001.png'
                Save-RasterPage $source $output
                [void]$pages.Add($output)
            }
            default {
                throw 'Windows 打印暂支持 PDF、PNG、JPEG、BMP、GIF、TIFF 和 TXT 文件。'
            }
        }
        if ($pages.Count -eq 0) {
            throw '没有可打印的页面。'
        }
        $documentName = New-PrintDocumentName $source
        Submit-PrintDocument $printer @($pages) $paper $orientation $color $duplex $copies $documentName
        $jobID = Find-SpoolerJobID $printer $documentName
        if ([string]::IsNullOrWhiteSpace($jobID)) {
            $jobID = 'completed'
        }
    } finally {
        Remove-TempDirectoryWithRetry $working
    }
    [Console]::Out.Write($jobID)
}

function Write-PrintJobStatus {
    Add-Type -AssemblyName System.Printing
    $printer = [string]$env:GOIM_PRINT_PRINTER
    $jobID = 0
    if (-not [int]::TryParse([string]$env:GOIM_PRINT_JOB, [ref]$jobID)) {
        Write-Output 'unknown'
        return
    }
    $server = New-Object System.Printing.LocalPrintServer
    $queue = $null
    try {
        $queue = $server.GetPrintQueue($printer)
        if ($env:GOIM_PRINT_MODE -eq 'cancel') {
            $job = $queue.GetJob($jobID)
            $job.Refresh()
            if ($job.IsDeleted -or $job.IsCompleted -or $job.IsPrinted) { throw 'The job has already ended.' }
            $job.Cancel()
            return
        }
        $job = $null
        try {
            $job = $queue.GetJob($jobID)
        } catch [System.Printing.PrintQueueException] {
            $queue.Refresh()
            $eventOutcome = Get-PrintServiceEventOutcome $printer $jobID ([string]$env:GOIM_PRINT_DOC_PREFIX) ([string]$env:GOIM_PRINT_SINCE)
            if ($eventOutcome -eq 'failed') {
                Write-Output 'failed'
            } elseif ($queue.IsInError -or $queue.IsOffline) {
                Write-Output 'unknown'
            } elseif ($eventOutcome -eq 'completed') {
                Write-Output 'completed'
            } else {
                # Windows spooler removes completed jobs immediately by default.
                Write-Output 'completed'
            }
            return
        }
        if ($job.IsInError -or $job.IsDeleted) {
            Write-Output 'failed'
        } elseif ($job.IsPrinted -or $job.IsCompleted) {
            Write-Output 'completed'
        } else {
            Write-Output 'queued'
        }
    } finally {
        if ($null -ne $queue) { $queue.Dispose() }
        $server.Dispose()
    }
}

switch ([string]$env:GOIM_PRINT_MODE) {
    'list' { Write-PrinterCatalog }
    'submit' { Submit-PrintJob }
    'status' { Write-PrintJobStatus }
    'cancel' { Write-PrintJobStatus }
    default { throw 'Unknown print helper mode.' }
}
