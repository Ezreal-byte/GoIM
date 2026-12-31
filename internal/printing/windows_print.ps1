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

function Test-MissingWinRtPdfRuntime($err, [bool]$duringInit = $false) {
    $current = $err
    while ($null -ne $current) {
        if ($current -is [System.AggregateException]) {
            foreach ($inner in $current.Flatten().InnerExceptions) {
                if (Test-MissingWinRtPdfRuntime $inner $duringInit) {
                    return $true
                }
            }
        }
        if ($current.HResult -eq -2147221164) {
            # REGDB_E_CLASSNOTREG (0x80040154)
            return $true
        }
        if ($current -is [System.TypeLoadException] -or ($duringInit -and $current -is [System.IO.FileNotFoundException])) {
            return $true
        }
        $msg = [string]$current.Message
        if ($msg -match '未注册|not registered|REGDB_E_CLASSNOTREG|0x80040154|System\.Runtime\.WindowsRuntime') {
            return $true
        }
        if ($duringInit -and $msg -match 'Windows\.Data\.Pdf') {
            return $true
        }
        $current = $current.InnerException
    }
    return $false
}

function Throw-WinRtPdfUnavailable {
    throw '当前 Windows 系统缺少内置 PDF 渲染组件（常见于 Windows Server 或精简版 LTSC 系统），暂不支持在此主机上打印 PDF，请使用完整版 Windows 10/11 共享打印机或改用图片/TXT 文件。'
}

function Initialize-PdfTypes {
    try {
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
    } catch {
        if (Test-MissingWinRtPdfRuntime $_.Exception $true) {
            Throw-WinRtPdfUnavailable
        }
        throw
    }
    if ($null -eq $script:AsTaskGeneric -or $null -eq $script:AsTaskAction) {
        Throw-WinRtPdfUnavailable
    }
}

function Unwrap-TaskException($ex) {
    $current = $ex
    while ($null -ne $current) {
        if ($current -is [System.AggregateException]) {
            $flat = $current.Flatten()
            if ($flat.InnerExceptions.Count -gt 0) {
                $current = $flat.InnerExceptions[0]
                continue
            }
        }
        if ($current -is [System.Reflection.TargetInvocationException] -and $null -ne $current.InnerException) {
            $current = $current.InnerException
            continue
        }
        break
    }
    return $current
}

function Wait-WinRt($operation, [Type]$resultType, [int]$timeoutMs = 60000) {
    $method = $script:AsTaskGeneric.MakeGenericMethod($resultType)
    $task = $method.Invoke($null, @($operation))
    try {
        if (-not $task.Wait($timeoutMs)) {
            throw 'Windows PDF 处理超时。'
        }
    } catch {
        throw (Unwrap-TaskException $_.Exception)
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
        throw (Unwrap-TaskException $_.Exception)
    }
}

function Open-Pdf([string]$path) {
    try {
        $file = Wait-WinRt ([Windows.Storage.StorageFile]::GetFileFromPathAsync($path)) ([Windows.Storage.StorageFile])
        return Wait-WinRt ([Windows.Data.Pdf.PdfDocument]::LoadFromFileAsync($file)) ([Windows.Data.Pdf.PdfDocument])
    } catch {
        if (Test-MissingWinRtPdfRuntime $_.Exception) {
            Throw-WinRtPdfUnavailable
        }
        throw
    }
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

function Read-TextDocument([string]$source) {
    $bytes = [System.IO.File]::ReadAllBytes($source)
    if ($bytes.Length -eq 0) {
        return ''
    }
    $text = $null
    if ($bytes.Length -ge 4 -and $bytes[0] -eq 0xFF -and $bytes[1] -eq 0xFE -and $bytes[2] -eq 0x00 -and $bytes[3] -eq 0x00) {
        $text = [System.Text.Encoding]::UTF32.GetString($bytes, 4, $bytes.Length - 4)
    } elseif ($bytes.Length -ge 4 -and $bytes[0] -eq 0x00 -and $bytes[1] -eq 0x00 -and $bytes[2] -eq 0xFE -and $bytes[3] -eq 0xFF) {
        $utf32be = New-Object System.Text.UTF32Encoding($true, $true)
        $text = $utf32be.GetString($bytes, 4, $bytes.Length - 4)
    } elseif ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF) {
        $text = [System.Text.Encoding]::UTF8.GetString($bytes, 3, $bytes.Length - 3)
    } elseif ($bytes.Length -ge 2 -and $bytes[0] -eq 0xFF -and $bytes[1] -eq 0xFE) {
        $text = [System.Text.Encoding]::Unicode.GetString($bytes, 2, $bytes.Length - 2)
    } elseif ($bytes.Length -ge 2 -and $bytes[0] -eq 0xFE -and $bytes[1] -eq 0xFF) {
        $text = [System.Text.Encoding]::BigEndianUnicode.GetString($bytes, 2, $bytes.Length - 2)
    } else {
        $strictUtf8 = New-Object System.Text.UTF8Encoding($false, $true)
        try {
            $text = $strictUtf8.GetString($bytes)
        } catch {
            try {
                $gb18030 = [System.Text.Encoding]::GetEncoding(54936)
                $text = $gb18030.GetString($bytes)
            } catch {
                $text = [System.Text.Encoding]::Default.GetString($bytes)
            }
        }
    }
    $text = $text.Replace("`r`n", "`n").Replace("`r", "`n").Replace("`0", '').Replace("`t", '    ')
    return $text
}

function Get-PaperPixelSize([string]$paper, [bool]$landscape) {
    # 200 DPI pixel canvas matching Save-PdfPage resolution.
    $dims = switch ($paper) {
        'A3'     { @(2339, 3307) }
        'Letter' { @(1700, 2200) }
        'Legal'  { @(1700, 2800) }
        default  { @(1654, 2339) }
    }
    if ($landscape) {
        return [pscustomobject]@{ Width = [int]$dims[1]; Height = [int]$dims[0] }
    }
    return [pscustomobject]@{ Width = [int]$dims[0]; Height = [int]$dims[1] }
}

function New-TextPrintFont([float]$pixelSize) {
    $candidates = @('Microsoft YaHei UI', 'Microsoft YaHei', 'SimSun', 'Consolas', 'Segoe UI')
    foreach ($name in $candidates) {
        try {
            $family = New-Object System.Drawing.FontFamily($name)
            try {
                if ($family.IsStyleAvailable([System.Drawing.FontStyle]::Regular)) {
                    return New-Object System.Drawing.Font($family, $pixelSize, [System.Drawing.FontStyle]::Regular, [System.Drawing.GraphicsUnit]::Pixel)
                }
            } finally {
                $family.Dispose()
            }
        } catch {
        }
    }
    return New-Object System.Drawing.Font([System.Drawing.FontFamily]::GenericSansSerif, $pixelSize, [System.Drawing.FontStyle]::Regular, [System.Drawing.GraphicsUnit]::Pixel)
}

function Save-TextPages([string]$source, [string]$working, [string]$paper, [bool]$landscape, [string]$range) {
    Add-Type -AssemblyName System.Drawing
    $text = Read-TextDocument $source
    if ([string]::IsNullOrWhiteSpace($text)) {
        throw '空文件无法打印。'
    }
    $canvas = Get-PaperPixelSize $paper $landscape
    $marginX = 130.0
    $marginY = 140.0
    $layoutRect = New-Object System.Drawing.RectangleF($marginX, $marginY, [float]($canvas.Width - $marginX * 2), [float]($canvas.Height - $marginY * 2))
    $layoutSize = New-Object System.Drawing.SizeF($layoutRect.Width, $layoutRect.Height)
    $font = $null
    $sf = $null
    $measureBmp = $null
    $measureGfx = $null
    $pageSlices = New-Object System.Collections.Generic.List[object]
    try {
        $font = New-TextPrintFont 29.0
        $sf = New-Object System.Drawing.StringFormat([System.Drawing.StringFormat]::GenericTypographic)
        $sf.FormatFlags = $sf.FormatFlags -bor [System.Drawing.StringFormatFlags]::MeasureTrailingSpaces
        $sf.Trimming = [System.Drawing.StringTrimming]::None
        $measureBmp = New-Object System.Drawing.Bitmap(1, 1, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
        $measureGfx = [System.Drawing.Graphics]::FromImage($measureBmp)
        $measureGfx.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAliasGridFit

        $offset = 0
        $totalLen = $text.Length
        $maxPages = 500
        while ($offset -lt $totalLen) {
            if ($pageSlices.Count -ge $maxPages) {
                throw "纯文本页数超过 $maxPages 页上限，请拆分后再打印。"
            }
            $remaining = $totalLen - $offset
            $window = [Math]::Min(16384, $remaining)
            $charsFitted = 0
            $linesFilled = 0
            while ($true) {
                $chunk = $text.Substring($offset, $window)
                $charsFitted = 0
                $linesFilled = 0
                [void]$measureGfx.MeasureString($chunk, $font, $layoutSize, $sf, [ref]$charsFitted, [ref]$linesFilled)
                if ($charsFitted -lt $window -or $window -ge $remaining) {
                    break
                }
                $window = [Math]::Min($window * 2, $remaining)
            }
            if ($charsFitted -le 0) {
                $charsFitted = 1
            }
            # Avoid splitting a UTF-16 surrogate pair across pages.
            if (($offset + $charsFitted) -lt $totalLen -and [char]::IsHighSurrogate($text[$offset + $charsFitted - 1])) {
                if ($charsFitted -gt 1) {
                    $charsFitted--
                } else {
                    $charsFitted++
                }
            }
            [void]$pageSlices.Add([pscustomobject]@{ Offset = $offset; Length = $charsFitted })
            $offset += $charsFitted
            # Consume a single newline right at the page break so the next page does not start with an extra blank line.
            if ($offset -lt $totalLen -and $text[$offset] -eq "`n" -and $text[$offset - 1] -ne "`n") {
                $offset++
            }
        }
        $selected = @(Get-SelectedPages $range $pageSlices.Count)
        $outputs = New-Object System.Collections.Generic.List[string]
        $brush = [System.Drawing.Brushes]::Black
        $number = 1
        foreach ($pageNumber in $selected) {
            $slice = $pageSlices[$pageNumber - 1]
            $pageText = $text.Substring($slice.Offset, $slice.Length)
            $output = Join-Path $working ('page-{0:D4}.png' -f $number)
            $bmp = New-Object System.Drawing.Bitmap($canvas.Width, $canvas.Height, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
            $gfx = $null
            try {
                $gfx = [System.Drawing.Graphics]::FromImage($bmp)
                $gfx.Clear([System.Drawing.Color]::White)
                $gfx.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAliasGridFit
                $gfx.DrawString($pageText, $font, $brush, $layoutRect, $sf)
                $bmp.Save($output, [System.Drawing.Imaging.ImageFormat]::Png)
            } finally {
                if ($null -ne $gfx) { $gfx.Dispose() }
                $bmp.Dispose()
            }
            [void]$outputs.Add($output)
            $number++
        }
        return $outputs.ToArray()
    } finally {
        if ($null -ne $measureGfx) { $measureGfx.Dispose() }
        if ($null -ne $measureBmp) { $measureBmp.Dispose() }
        if ($null -ne $sf) { $sf.Dispose() }
        if ($null -ne $font) { $font.Dispose() }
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
                foreach ($output in @(Save-TextPages $source $working $paper $landscape $range)) {
                    [void]$pages.Add($output)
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
    $printer = [string]$env:GOIM_PRINT_PRINTER
    $jobID = 0
    if ([string]::IsNullOrWhiteSpace($printer) -or -not [int]::TryParse([string]$env:GOIM_PRINT_JOB, [ref]$jobID)) {
        Write-Output 'unknown'
        return
    }
    Add-Type -AssemblyName System.Printing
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
