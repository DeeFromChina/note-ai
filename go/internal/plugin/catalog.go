package plugin

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strings"
)

const catalogSignatureVersion = "note-ai-plugin-catalog-v1"

var (
	// ErrCatalogSignatureMissing 表示中心目录条目没有带签名：
	// 无签名就无法证明条目出自中心，一律拒绝而不是降级为「只校验摘要」。
	ErrCatalogSignatureMissing = errors.New("plugin catalog entry is not signed")
	// ErrCatalogSignatureInvalid 表示签名与条目内容不匹配，条目可能被篡改。
	ErrCatalogSignatureInvalid = errors.New("plugin catalog signature is invalid")
	// ErrCatalogPublicKeyMissing 表示宿主没有配置验签公钥：
	// fail closed，宁可中心安装不可用，也不接受无法验证来源的条目。
	ErrCatalogPublicKeyMissing = errors.New("plugin catalog public key is not configured")
	// ErrCatalogPublicKeyInvalid 表示配置的公钥不是合法的 ed25519 公钥。
	ErrCatalogPublicKeyInvalid = errors.New("plugin catalog public key is invalid")
	// ErrCenterURLInsecure 表示插件中心地址不是 HTTPS（回环地址除外）。
	ErrCenterURLInsecure = errors.New("plugin center url must use https")
	// ErrCenterURLInvalid 表示插件中心地址无法解析或缺少 host。
	ErrCenterURLInvalid = errors.New("plugin center url is invalid")
)

// catalogSignaturePayload 生成待签名的规范化载荷。
// 用「固定版本行 + 逐字段一行」的纯文本格式，避免 JSON 序列化细节（字段顺序、
// 空白、转义）导致插件方与宿主算出的字节不一致。字段顺序固定，不得增删。
// permissions 与中心约定为「排序后逗号拼接」，空数组记为空字符串。
func catalogSignaturePayload(entry catalogEntry) string {
	permissions := append([]string(nil), entry.Permissions...)
	sort.Strings(permissions)
	lines := []string{
		catalogSignatureVersion,
		strings.TrimSpace(entry.ID),
		strings.TrimSpace(entry.Version),
		strings.ToLower(strings.TrimSpace(entry.DownloadSHA256)),
		strings.TrimSpace(entry.MinHostVersion),
		strings.Join(permissions, ","),
	}
	return strings.Join(lines, "\n")
}

// parseCatalogPublicKey 解析 base64 编码的 ed25519 公钥。
// 空值返回 ErrCatalogPublicKeyMissing，交由调用方决定是拒绝还是跳过。
func parseCatalogPublicKey(encoded string) (ed25519.PublicKey, error) {
	raw := strings.TrimSpace(encoded)
	if raw == "" {
		return nil, ErrCatalogPublicKeyMissing
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrCatalogPublicKeyInvalid, err)
	}
	if len(decoded) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: expected %d bytes, got %d", ErrCatalogPublicKeyInvalid, ed25519.PublicKeySize, len(decoded))
	}
	return ed25519.PublicKey(decoded), nil
}

// verifyCatalogSignature 校验目录条目的 ed25519 签名。
// 签名覆盖 id / version / download_sha256 / min_host_version / permissions：
// 中心改任一项都必须重签，否则验签失败，防止「中心被篡改即可投毒」。
func verifyCatalogSignature(entry catalogEntry, publicKeyBase64 string) error {
	publicKey, err := parseCatalogPublicKey(publicKeyBase64)
	if err != nil {
		return err
	}
	encodedSignature := strings.TrimSpace(entry.Signature)
	if encodedSignature == "" {
		return ErrCatalogSignatureMissing
	}
	signature, err := base64.StdEncoding.DecodeString(encodedSignature)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrCatalogSignatureInvalid, err)
	}
	if len(signature) != ed25519.SignatureSize {
		return fmt.Errorf("%w: expected %d bytes, got %d", ErrCatalogSignatureInvalid, ed25519.SignatureSize, len(signature))
	}
	if !ed25519.Verify(publicKey, []byte(catalogSignaturePayload(entry)), signature) {
		return ErrCatalogSignatureInvalid
	}
	return nil
}
