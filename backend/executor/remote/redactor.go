package remote

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
	"sync"
)

var ErrOutputLimit = errors.New("remote output exceeded limit")
var patterns = []*regexp.Regexp{
	regexp.MustCompile(`[a-z0-9]{6}\.[a-z0-9]{16}`),
	regexp.MustCompile(`(?i)[a-f0-9]{64}`),
	regexp.MustCompile(`(?i)\bBearer[ \t]+\S+`),
	regexp.MustCompile(`eyJ[a-zA-Z0-9_-]+\.[a-zA-Z0-9_-]+\.[a-zA-Z0-9_-]+`),
	regexp.MustCompile(`hm_[a-fA-F0-9-]{36}_[a-zA-Z0-9_-]{43}`),
	regexp.MustCompile(`(?i)(password|token|secret|private.?key|certificate.?key)[ \t]*[:=][ \t]*\S+`),
}

type Redactor struct {
	mu            sync.Mutex
	buffer        bytes.Buffer
	overflow, pem bool
	tail          []byte
	total         int64
	secrets       []string
	emit          func(string) error
	failure       func()
	err           error
}

func NewRedactor(secrets []string, emit func(string) error, failure func()) *Redactor {
	return &Redactor{secrets: append([]string{}, secrets...), emit: emit, failure: failure}
}
func (r *Redactor) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.total += int64(len(p))
	if r.total > 64<<20 && r.err == nil {
		r.err = ErrOutputLimit
		if r.failure != nil {
			r.failure()
		}
	}
	for _, c := range p {
		if c == '\n' {
			r.line()
			continue
		}
		if r.err != nil {
			continue
		}
		if r.overflow {
			r.tail = append(r.tail, c)
			if len(r.tail) > 100 {
				r.tail = r.tail[len(r.tail)-100:]
			}
			text := string(r.tail)
			if strings.Contains(text, "-----BEGIN") && strings.Contains(text, "PRIVATE KEY-----") {
				r.pem = true
			}
			continue
		}
		if r.buffer.Len() >= 8192 {
			r.overflow = true
			r.tail = append([]byte{}, r.buffer.Bytes()[r.buffer.Len()-100:]...)
			r.buffer.Reset()
			r.tail = append(r.tail, c)
			continue
		}
		r.buffer.WriteByte(c)
	}
	return len(p), nil
}
func (r *Redactor) line() {
	line := strings.TrimSuffix(r.buffer.String(), "\r")
	r.buffer.Reset()
	if r.overflow {
		line = "[oversized log line omitted]"
		r.overflow = false
	}
	if r.err != nil {
		return
	}
	if strings.Contains(line, "-----BEGIN") && strings.Contains(line, "PRIVATE KEY-----") {
		r.pem = true
		line = "[private key redacted]"
	} else if r.pem {
		if strings.Contains(line, "-----END") && strings.Contains(line, "PRIVATE KEY-----") {
			r.pem = false
		}
		return
	}
	for _, secret := range r.secrets {
		if secret != "" {
			line = strings.ReplaceAll(line, secret, "[redacted]")
		}
	}
	for _, pattern := range patterns {
		line = pattern.ReplaceAllString(line, "[redacted]")
	}
	if r.emit != nil {
		if e := r.emit(strings.ReplaceAll(strings.ToValidUTF8(line, "�"), "\x00", "�")); e != nil {
			r.err = e
			if r.failure != nil {
				r.failure()
			}
		}
	}
}
func (r *Redactor) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.buffer.Len() > 0 || r.overflow {
		r.line()
	}
	return r.err
}
