package desktop

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"goim/internal/desktop/fileglyph"
	"goim/internal/domain"
	"goim/internal/fileicon"
)

var fileTypeGlyphs = map[string]*gfx.Icon{
	"android":     &fileglyph.Android,
	"apple":       &fileglyph.Apple,
	"archive":     &fileglyph.Archive,
	"audio":       &fileglyph.Audio,
	"c":           &fileglyph.C,
	"cad":         &fileglyph.Cad,
	"certificate": &fileglyph.Certificate,
	"console":     &fileglyph.Console,
	"cpp":         &fileglyph.Cpp,
	"csharp":      &fileglyph.Csharp,
	"css":         &fileglyph.Css,
	"dart":        &fileglyph.Dart,
	"database":    &fileglyph.Database,
	"disc":        &fileglyph.Disc,
	"docker":      &fileglyph.Docker,
	"document":    &fileglyph.Document,
	"ebook":       &fileglyph.Ebook,
	"exe":         &fileglyph.Exe,
	"file":        &fileglyph.File,
	"folder":      &fileglyph.Folder,
	"font":        &fileglyph.Font,
	"git":         &fileglyph.Git,
	"go":          &fileglyph.Go,
	"gradle":      &fileglyph.Gradle,
	"html":        &fileglyph.Html,
	"image":       &fileglyph.Image,
	"java":        &fileglyph.Java,
	"javascript":  &fileglyph.Javascript,
	"json":        &fileglyph.Json,
	"key":         &fileglyph.Key,
	"kotlin":      &fileglyph.Kotlin,
	"license":     &fileglyph.License,
	"lock":        &fileglyph.Lock,
	"log":         &fileglyph.Log,
	"lua":         &fileglyph.Lua,
	"markdown":    &fileglyph.Markdown,
	"nginx":       &fileglyph.Nginx,
	"nodejs":      &fileglyph.Nodejs,
	"pdf":         &fileglyph.Pdf,
	"php":         &fileglyph.Php,
	"powerpoint":  &fileglyph.Powerpoint,
	"powershell":  &fileglyph.Powershell,
	"proto":       &fileglyph.Proto,
	"python":      &fileglyph.Python,
	"react":       &fileglyph.React,
	"readme":      &fileglyph.Readme,
	"ruby":        &fileglyph.Ruby,
	"rust":        &fileglyph.Rust,
	"sass":        &fileglyph.Sass,
	"settings":    &fileglyph.Settings,
	"svg":         &fileglyph.Svg,
	"swift":       &fileglyph.Swift,
	"table":       &fileglyph.Table,
	"toml":        &fileglyph.Toml,
	"typescript":  &fileglyph.Typescript,
	"video":       &fileglyph.Video,
	"vue":         &fileglyph.Vue,
	"word":        &fileglyph.Word,
	"xml":         &fileglyph.Xml,
	"yaml":        &fileglyph.Yaml,
}

func fileTypeIcon(file domain.File) *gfx.Icon {
	return fileTypeGlyphs[fileicon.Kind(file.Name, file.MIME, file.Folder || file.ShareFolder)]
}

func drawFileIcon(theme ui.Theme, icon *gfx.Icon, tile, size float32) {
	ui.Row().Size(tile, tile).Radius(radiusControl).Background(theme.Muted).Center().Children(func() {
		ui.Icon(*icon).Size(size, size).Color(theme.MutedForeground)
	})
}
