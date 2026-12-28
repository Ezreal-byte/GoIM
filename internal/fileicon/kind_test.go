package fileicon

import "testing"

func TestKind(t *testing.T) {
	cases := []struct {
		name, mime string
		folder     bool
		want       string
	}{
		{"invoice.PdF", "", false, "pdf"}, {"table.ods", "", false, "table"}, {"slides.PPTX", "", false, "powerpoint"},
		{"release.tar.gz", "", false, "archive"}, {"notes.md", "", false, "markdown"}, {"photo.jpg", "", true, "folder"},
		{"录音", "Audio/ogg; codecs=opus", false, "audio"}, {"movie", "video/mp4", false, "video"},
		{"blob", "application/pdf", false, "pdf"}, {"source.go", "text/plain", false, "go"},
		{"Main.TSX", "", false, "react"}, {"app.PY", "", false, "python"}, {"install.PS1", "", false, "powershell"},
		{"project.TOML", "", false, "toml"}, {"folder.yml", "", true, "folder"}, {"Tool.APP", "", true, "folder"},
		{"README.md", "", false, "readme"}, {"PACKAGE.JSON", "", false, "nodejs"}, {"docker-compose.yaml", "", false, "docker"},
		{".gitignore", "", false, "git"}, {".profile", "", false, "settings"}, {"talk.key", "", false, "powerpoint"}, {"id_rsa.pub", "", false, "key"},
		{"client.deb", "", false, "exe"}, {"unnamed", "text/css", false, "css"}, {"", "", false, "file"},
		{"unusual.unknown", "application/octet-stream", false, "file"},
		{"proposal.docx", "", false, "word"}, {"report.wps", "", false, "word"},
		{"MainActivity.kt", "", false, "kotlin"}, {"build.gradle.kts", "", false, "kotlin"},
		{"app.dart", "", false, "dart"}, {"logo.svg", "", false, "svg"},
		{"Inter.woff2", "", false, "font"}, {"manual.epub", "", false, "ebook"},
		{"GoIM.apk", "", false, "android"}, {"GoIM.dmg", "", false, "apple"},
		{"part.step", "", false, "cad"}, {"drawing.dwg", "", false, "cad"},
		{"service.proto", "", false, "proto"}, {"schema.graphql", "", false, "proto"},
		{"ubuntu.iso", "", false, "disc"},
		{"doc-mime", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", false, "word"},
		{"apk-mime", "application/vnd.android.package-archive", false, "android"},
		{"svg-mime", "image/svg+xml", false, "svg"},
	}
	for _, tc := range cases {
		if got := Kind(tc.name, tc.mime, tc.folder); got != tc.want {
			t.Errorf("Kind(%q,%q,%t) = %q; want %q", tc.name, tc.mime, tc.folder, got, tc.want)
		}
	}
	for name, kind := range byName {
		if len(SVG(kind)) == 0 {
			t.Fatalf("%s refers to missing SVG %q", name, kind)
		}
	}
	for ext, kind := range byExtension {
		if len(SVG(kind)) == 0 {
			t.Fatalf("%s refers to missing SVG %q", ext, kind)
		}
	}
	entries, err := sources.ReadDir("svg")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 60 {
		t.Fatalf("expected at least 60 file-type SVG icons, got %d", len(entries))
	}
}
