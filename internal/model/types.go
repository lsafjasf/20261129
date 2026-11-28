// Package model defines the synthetic DCP manifest model consumed by the
// KDM auditor.
//
// SECURITY BOUNDARY: every credential-related field (CertThumbprint,
// CertIssuer, CertSerial, KeyId) is an opaque identifier string. The auditor
// only compares and presence-checks these identifiers. It never parses X.509
// certificates, never decodes private keys, and never opens KDM ciphertext.
package model

// Package is one encrypted DCP delivery, modeled after ASSETMAP + PKL + CPL +
// the KDM targeting plan that belongs to the release.
type Package struct {
	PackageID   string      `json:"packageId"`
	Label       string      `json:"label"`
	Assets      []Asset     `json:"assets"`
	Composition CPL         `json:"composition"`
	KDM         KDMPlan     `json:"kdm"`
	Projectors  []Projector `json:"projectors"`
}

// Asset is one entry in ASSETMAP/PKL. Hash fields are opaque digests; the
// auditor compares strings, it does not hash real media.
type Asset struct {
	ID         string `json:"id"`
	File       string `json:"file"`
	Kind       string `json:"kind"` // mxf.video | mxf.audio | cpl | pkl | assetmap
	Size       int64  `json:"size"`
	ActualSize int64  `json:"actualSize,omitempty"`
	PackedHash string `json:"packedHash"`
	ActualHash string `json:"actualHash,omitempty"`
	Encrypted  bool   `json:"encrypted"`
	// KeyId is the opaque key identifier carried in the MXF CryptographicFrame
	// descriptor. Empty means the identifier the KDM must address is missing.
	KeyId string `json:"keyId,omitempty"`
}

// CPL is the composition playlist.
type CPL struct {
	ID               string `json:"id"`
	ContentTitleText string `json:"contentTitleText"`
	Reels            []Reel `json:"reels"`
}

// Reel references encrypted assets by asset ID and records the KeyId the CPL
// resource expects its KDM key to be wrapped under.
type Reel struct {
	ID        string     `json:"id"`
	Resources []Resource `json:"resources"`
}

type Resource struct {
	AssetID string `json:"assetId"`
	// KeyId is what the composition declares for this resource. It must match
	// the encrypted asset's own KeyId and must be non-empty when encrypted.
	KeyId string `json:"keyId,omitempty"`
}

// KDMPlan models the targeting decisions that drive KDM generation, without
// holding any key material or certificate payload.
type KDMPlan struct {
	ID         string      `json:"id"`
	CPLID      string      `json:"cplId"`
	Recipients []Recipient `json:"recipients"`
}

// Recipient binds one projector to the content-key identifiers the generated
// KDM will deliver. All certificate fields are opaque identifiers.
type Recipient struct {
	ProjectorID     string   `json:"projectorId"`
	CertThumbprint  string   `json:"certThumbprint,omitempty"`
	CertIssuer      string   `json:"certIssuer,omitempty"`
	CertSerial      string   `json:"certSerial,omitempty"`
	DeliveredKeyIds []string `json:"deliveredKeyIds"`
}

// Projector is a playback device that the release must reach.
type Projector struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Venue          string `json:"venue"`
	CertThumbprint string `json:"certThumbprint,omitempty"`
	// InRelease marks whether this projector is supposed to receive a KDM.
	InRelease bool `json:"inRelease"`
}
