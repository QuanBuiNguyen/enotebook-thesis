package services

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// W05 — bảo vệ bí mật ở trạng thái lưu trữ (finding OPS-01).
//
// API key của AI provider trước đây nằm dạng chữ thường trong DB: backup, bản
// sao DB hay bất kỳ ai đọc được file đều thấy key. Ở đây key được mã hoá
// AES-256-GCM bằng khoá riêng của vận hành (ENOTE_SECRET_KEY hoặc
// ENOTE_SECRET_KEY_FILE), có tiền tố phiên bản để:
//   - giá trị cũ (chưa mã hoá) vẫn đọc được trong cửa sổ nâng cấp;
//   - khoá sai KHÔNG làm mất cấu hình: bản mã giữ nguyên trong DB, chỉ báo lỗi
//     rõ ràng, khôi phục lại đúng khoá là đọc được tiếp.

const (
	// secretPrefix — đánh dấu giá trị đã mã hoá kèm phiên bản thuật toán.
	secretPrefix = "enc:v1:"
	// secretKeyMinLen — độ dài tối thiểu của vật liệu khoá (32 byte).
	secretKeyMinLen = 32
)

// ErrSecretBoxDisabled — chưa cấu hình khoá nên không giải mã được.
var ErrSecretBoxDisabled = errors.New("chưa cấu hình ENOTE_SECRET_KEY nên không giải mã được bí mật đã mã hoá")

// SecretBox mã hoá/giải mã bí mật bằng AES-256-GCM.
type SecretBox struct {
	aead    cipher.AEAD
	enabled bool
}

// NewSecretBox nhận vật liệu khoá từ cấu hình. Hỗ trợ:
//
//	raw:...        hoặc chuỗi trần  — dùng trực tiếp làm vật liệu
//	base64:...                      — giải mã base64 trước
//	hex:...                         — giải mã hex trước
//	file:/đường/dẫn                 — đọc nội dung file (khuyến nghị cho vận hành)
//
// Vật liệu được băm SHA-256 thành khoá 32 byte. Trả về box ở trạng thái TẮT khi
// cấu hình rỗng, để môi trường phát triển vẫn chạy được (có cảnh báo ở nơi gọi).
func NewSecretBox(material string) (*SecretBox, error) {
	material = strings.TrimSpace(material)
	if material == "" {
		return &SecretBox{enabled: false}, nil
	}

	switch {
	case strings.HasPrefix(material, "file:"):
		path := strings.TrimSpace(strings.TrimPrefix(material, "file:"))
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("không đọc được file khoá %s: %w", path, err)
		}
		material = strings.TrimSpace(string(data))
	case strings.HasPrefix(material, "base64:"):
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(material, "base64:")))
		if err != nil {
			return nil, fmt.Errorf("khoá base64 không hợp lệ: %w", err)
		}
		material = string(decoded)
	case strings.HasPrefix(material, "hex:"):
		decoded, err := decodeHex(strings.TrimSpace(strings.TrimPrefix(material, "hex:")))
		if err != nil {
			return nil, fmt.Errorf("khoá hex không hợp lệ: %w", err)
		}
		material = string(decoded)
	}

	if len(material) < secretKeyMinLen {
		return nil, fmt.Errorf("khoá bí mật phải có ít nhất %d ký tự", secretKeyMinLen)
	}
	key := sha256.Sum256([]byte(material))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &SecretBox{aead: aead, enabled: true}, nil
}

func decodeHex(value string) ([]byte, error) {
	if len(value)%2 != 0 {
		return nil, errors.New("độ dài hex lẻ")
	}
	out := make([]byte, len(value)/2)
	for i := 0; i < len(out); i++ {
		hi, ok1 := hexNibble(value[i*2])
		lo, ok2 := hexNibble(value[i*2+1])
		if !ok1 || !ok2 {
			return nil, errors.New("ký tự hex không hợp lệ")
		}
		out[i] = hi<<4 | lo
	}
	return out, nil
}

func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

// Enabled cho biết đã có khoá hay chưa.
func (b *SecretBox) Enabled() bool { return b != nil && b.enabled }

// IsEncryptedSecret kiểm tra một giá trị đã được mã hoá chưa.
func IsEncryptedSecret(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), secretPrefix)
}

// Encrypt mã hoá bí mật. Giá trị rỗng giữ nguyên rỗng; khi box tắt thì trả lại
// nguyên giá trị (môi trường dev không cấu hình khoá).
func (b *SecretBox) Encrypt(plain string) (string, error) {
	if strings.TrimSpace(plain) == "" {
		return plain, nil
	}
	if !b.Enabled() {
		return plain, nil
	}
	if IsEncryptedSecret(plain) {
		// Đã mã hoá (ví dụ form gửi lại giá trị cũ) thì không mã hoá hai lần.
		return plain, nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := b.aead.Seal(nonce, nonce, []byte(plain), nil)
	return secretPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt giải mã bí mật. Giá trị chưa có tiền tố được coi là dữ liệu cũ dạng
// chữ thường và trả về nguyên trạng (cửa sổ tương thích ngược).
func (b *SecretBox) Decrypt(stored string) (string, error) {
	if !IsEncryptedSecret(stored) {
		return stored, nil
	}
	if !b.Enabled() {
		return "", ErrSecretBoxDisabled
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(stored), secretPrefix)))
	if err != nil {
		return "", fmt.Errorf("bí mật mã hoá không đúng định dạng: %w", err)
	}
	nonceSize := b.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("bí mật mã hoá bị cắt ngắn")
	}
	plain, err := b.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return "", errors.New("không giải mã được bí mật: khoá ENOTE_SECRET_KEY không khớp")
	}
	return string(plain), nil
}

// --- Làm sạch thông tin bí mật trước khi ghi log ---

var (
	redactBearer    = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._\-+/=]{6,}`)
	redactKeyLike   = regexp.MustCompile(`\b(?:sk|pk|ogw_live|ogw_test|api|key)[-_][A-Za-z0-9_\-]{8,}\b`)
	redactQueryTok  = regexp.MustCompile(`(?i)([?&](?:token|api_key|apikey|access_token|key)=)[^&\s"']+`)
	redactJSONField = regexp.MustCompile(`(?i)("(?:api_key|apikey|apiKey|token|password|secret|authorization)"\s*:\s*")[^"]*(")`)
	redactLongBlob  = regexp.MustCompile(`\b[A-Za-z0-9+/]{40,}={0,2}\b`)
)

// RedactSecrets thay thế mọi dạng credential bằng "***" để log không chứa bí
// mật (gate W05: "log không có credential").
func RedactSecrets(text string) string {
	if text == "" {
		return text
	}
	text = redactJSONField.ReplaceAllString(text, "${1}***${2}")
	text = redactBearer.ReplaceAllString(text, "${1}***")
	text = redactQueryTok.ReplaceAllString(text, "${1}***")
	text = redactKeyLike.ReplaceAllString(text, "***")
	text = redactLongBlob.ReplaceAllString(text, "***")
	return text
}
