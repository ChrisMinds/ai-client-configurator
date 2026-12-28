package updater

// RepoPath is the public Gitee repository (owner/repo) that hosts releases.
const RepoPath = "mintforge/ai-client-configurator"

// GiteeBase is the Gitee web/API origin. Tests override it with a local server.
const GiteeBase = "https://gitee.com"

// ChecksumAssetName is the release asset that carries SHA-256 digests of the
// downloadable executables (sha256sum format: "<hex>  <file>").
const ChecksumAssetName = "SHA256SUMS.txt"
