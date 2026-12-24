package domain

import "time"

// UpdateSourceMode chooses where this GoIM client checks and downloads updates.
// The zero value keeps official GitHub Releases as the default.
type UpdateSourceMode string

const (
	UpdateSourceGitHub    UpdateSourceMode = ""
	UpdateSourceLANPeer   UpdateSourceMode = "lan_peer"
	UpdateSourceLANManual UpdateSourceMode = "lan_manual"
)

// UpdateSourceConfig persists the user's selected update source.
type UpdateSourceConfig struct {
	Mode      UpdateSourceMode `json:",omitempty"`
	PeerID    string           `json:",omitempty"`
	PeerName  string           `json:",omitempty"`
	ManualURL string           `json:",omitempty"`
}

// UpdateMirrorConfig persists the admin's local LAN update mirror settings.
// Zero value disables the mirror and hides the left-rail management entry.
type UpdateMirrorConfig struct {
	Enabled       bool   `json:",omitempty"`
	Port          int    `json:",omitempty"` // 0 reuses LAN file-sharing port; 1..65535 binds a dedicated fixed port
	MaxConcurrent int    `json:",omitempty"` // 0 means DefaultUpdateMirrorMaxConcurrent (6), range 1..32
	StorageDir    string `json:",omitempty"` // empty uses <UserCacheDir>/GoIM/update-mirror
}

const (
	DefaultUpdateMirrorMaxConcurrent = 6
	MaxUpdateMirrorMaxConcurrent     = 32
)

func (c UpdateMirrorConfig) EffectiveMaxConcurrent() int {
	if c.MaxConcurrent <= 0 {
		return DefaultUpdateMirrorMaxConcurrent
	}
	if c.MaxConcurrent > MaxUpdateMirrorMaxConcurrent {
		return MaxUpdateMirrorMaxConcurrent
	}
	return c.MaxConcurrent
}

// PeerUpdateMirror describes a remote GoIM peer's LAN update mirror capability.
// Wire announcements only carry Enabled, LatestVersion, Port, Assets and UpdatedAt;
// Endpoint is derived locally from the authenticated direct mTLS connection.
type PeerUpdateMirror struct {
	Enabled       bool      `json:",omitempty"`
	LatestVersion string    `json:",omitempty"`
	Port          uint16    `json:",omitempty"`
	Assets        []string  `json:",omitempty"`
	UpdatedAt     time.Time `json:",omitempty"`
	Endpoint      string    `json:"-"`
}

// UpdateMirrorAsset describes one official release package entry in a version.
type UpdateMirrorAsset struct {
	Name      string
	OS        string
	Arch      string
	Format    string
	Size      int64
	SHA256    string
	Cached    bool
	Downloads uint64
}

// UpdateMirrorVersion represents one verified official release stored on the admin node.
type UpdateMirrorVersion struct {
	Version      string
	Date         time.Time
	ImportedAt   time.Time
	NotesSummary string
	HasNotes     bool
	Assets       []UpdateMirrorAsset
	CachedCount  int
	TotalCount   int
	CachedBytes  int64
	Downloads    uint64
}

// UpdateMirrorReleaseOption is an official GitHub release available for pulling.
type UpdateMirrorReleaseOption struct {
	Version string
	Date    time.Time
	Cached  bool
}

// UpdateMirrorPullRequest asks the admin mirror to download selected assets for a version.
type UpdateMirrorPullRequest struct {
	Version     string
	AssetNames  []string // empty means default recommended Windows x64 assets; or explicit filenames
	SetAsLatest bool
}

// UpdateMirrorPullTask tracks an active GitHub pull in the admin mirror UI.
type UpdateMirrorPullTask struct {
	Active      bool
	Version     string
	CurrentFile string
	Completed   int
	Total       int
	BytesDone   int64
	BytesTotal  int64
	Speed       float64
	Progress    float32
	Error       string
}

// UpdateMirrorState is the live admin snapshot surfaced to the desktop UI.
type UpdateMirrorState struct {
	Running         bool
	Endpoint        string
	StorageDir      string
	LatestVersion   string
	ActiveDownloads int
	MaxConcurrent   int
	TotalDownloads  uint64
	BytesServed     int64
	Versions        []UpdateMirrorVersion
	Catalog         []UpdateMirrorReleaseOption
	CatalogLoading  bool
	CatalogError    string
	Pull            UpdateMirrorPullTask
	LastError       string
}
