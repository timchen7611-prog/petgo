package file

import (
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/config"
)

var allowedExtensions = map[string]struct{}{
	"jpg": {}, "jpeg": {}, "png": {}, "webp": {}, "gif": {}, "pdf": {},
	"mp4": {}, "mov": {}, "webm": {},
	"mp3": {}, "wav": {}, "m4a": {}, "aac": {}, "ogg": {}, "amr": {},
	"doc": {}, "docx": {}, "xls": {}, "xlsx": {}, "txt": {},
}

type Service struct {
	UploadDir     string
	PublicBaseURL string
}

func New(cfg config.Config) *Service {
	return &Service{UploadDir: cfg.UploadDir, PublicBaseURL: strings.TrimRight(cfg.PublicBaseURL, "/")}
}

func (s *Service) Store(filename string, r io.Reader, size int64) (string, error) {
	if r == nil || size <= 0 {
		return "", biz.New(400, "上传文件不能为空")
	}
	if size > 20<<20 {
		return "", biz.New(400, "文件大小不能超过20MB")
	}
	ext := extension(filename)
	if _, ok := allowedExtensions[ext]; !ok {
		return "", biz.New(400, "不支持的文件类型")
	}
	name := randomHex(16) + "." + ext
	root, err := filepath.Abs(s.UploadDir)
	if err != nil {
		return "", biz.New(500, "文件保存失败")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", biz.New(500, "文件保存失败")
	}
	target := filepath.Join(root, name)
	rel, err := filepath.Rel(root, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", biz.New(400, "非法文件名")
	}
	out, err := os.Create(target)
	if err != nil {
		return "", biz.New(500, "文件保存失败")
	}
	defer out.Close()
	if _, err := io.Copy(out, r); err != nil {
		return "", biz.New(500, "文件保存失败")
	}
	return s.PublicBaseURL + "/files/" + name, nil
}

func (s *Service) PublicURL(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", biz.New(400, "文件路径不能为空")
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path, nil
	}
	clean := strings.ReplaceAll(path, "\\", "/")
	for strings.HasPrefix(clean, "/") {
		clean = strings.TrimPrefix(clean, "/")
	}
	if strings.Contains(clean, "..") || strings.HasPrefix(clean, "/") || strings.Contains(clean, "//") {
		return "", biz.New(400, "非法文件路径")
	}
	return s.PublicBaseURL + "/files/" + clean, nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "file"
	}
	const hexdigits = "0123456789abcdef"
	out := make([]byte, n*2)
	for i, b := range buf {
		out[i*2] = hexdigits[b>>4]
		out[i*2+1] = hexdigits[b&0x0f]
	}
	return string(out)
}

func extension(name string) string {
	name = filepath.Base(name)
	index := strings.LastIndex(name, ".")
	if index < 0 || index == len(name)-1 {
		return ""
	}
	return strings.ToLower(name[index+1:])
}

func (s *Service) Root() (string, error) {
	root, err := filepath.Abs(s.UploadDir)
	if err != nil {
		return "", fmt.Errorf("上传目录: %w", err)
	}
	return root, nil
}
