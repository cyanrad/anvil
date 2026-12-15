package agent

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"steel/internal/store"
)

// Both the composer and dispatch use the CLI's capability, not the selected chat model.
var nativeImageTools = map[string]string{
	"gemini": "image-generator subagent",
	"cursor": "GenerateImage tool",
	"openai": "image_gen tool",
}

var imageMentionRE = regexp.MustCompile(`(?i)(?:^|[\s(\[])#image(?:$|[\s.,!?;:)\]])`)

func buildImageGenerationPromptPrefix(providerID, prompt string) string {
	tool := nativeImageTools[providerID]
	if tool == "" || !matchesPromptCommand(prompt, imageMentionRE) {
		return ""
	}
	return fmt.Sprintf("[Steel Image Generation]\nThe user requested #Image for this turn. Use your built-in %s to generate the requested image. Follow the user's output location if specified. For the inline preview, report the absolute local path of each finished image in backticks in your final reply (no Markdown image embeds). Use the original provider artifact path if the destination is outside the workspace. If generation is unavailable, say so instead of substituting a drawing script or an external service.\n[/Steel Image Generation]\n\n", tool)
}

func isImageTool(name, summary string) bool {
	switch strings.ToLower(name) {
	case "generateimage", "generate_image", "image-generator", "image_gen", "imagegen", "image_generation", "image_gen.imagegen":
		return true
	case "invoke_subagent":
		return strings.Contains(strings.ToLower(summary), "image-generator")
	}
	return false
}

// Cursor can report a structured path instead of a text tool result.
func cursorImageOutput(result map[string]any) string {
	body, _ := result["success"].(map[string]any)
	for _, key := range []string{"filePath", "imagePath", "outputPath", "path", "file_path", "image_path"} {
		if path, ok := body[key].(string); ok && path != "" {
			return "`" + path + "`"
		}
	}
	return cursorToolOutput(result)
}

// Collect only paths reported by this turn's image tools or final answer.
// Never scan a provider's cache for the newest image: other chats may be running.
type imageCollector struct {
	roots   []string
	started time.Time
	seen    map[[32]byte]bool
}

func newImageCollector(provider, workDir string, started time.Time) *imageCollector {
	roots := []string{workDir}
	if home, err := os.UserHomeDir(); err == nil {
		switch provider {
		case "cursor":
			roots = append(roots, filepath.Join(home, ".cursor", "projects"), filepath.Join(home, ".cursor", "assets"))
		case "gemini":
			roots = append(roots, filepath.Join(home, ".gemini"))
		case "openai":
			if codexHome := codexHomeDir(); codexHome != "" {
				roots = append(roots, codexHome)
			}
		}
	}
	return &imageCollector{roots: roots, started: started, seen: make(map[[32]byte]bool)}
}

// Absolute paths in CLI output can be unquoted and contain spaces. Also accept
// quoted or Markdown-linked workspace-relative filenames and local file URLs.
var imagePathRE = regexp.MustCompile(`(?im)(?:[\x60"(<]|(?:^|\s)(file:///|[a-z]:[/\\]|/))([^\x60"<>\r\n]*?\.(?:png|jpe?g|webp|gif|bmp))\b`)

func (c *imageCollector) collect(st *store.Store, projectID, output string) []store.ChatAttachment {
	var images []store.ChatAttachment
	for _, match := range imagePathRE.FindAllStringSubmatch(output, 32) {
		path := match[1] + match[2]
		if strings.HasPrefix(strings.ToLower(path), "file:///") {
			path = path[len("file://"):]
			if len(path) > 2 && path[2] == ':' {
				path = path[1:]
			}
		}
		if decoded, err := url.PathUnescape(path); err == nil {
			path = decoded
		}
		data := readGeneratedFile(c.roots, c.started, filepath.FromSlash(path))
		if len(data) == 0 {
			continue
		}
		hash := sha256.Sum256(data)
		if c.seen[hash] {
			continue
		}
		image, err := store.SaveGeneratedImage(st, projectID, path, data)
		if err == nil {
			c.seen[hash] = true
			images = append(images, image)
		}
	}
	return images
}

func readGeneratedFile(roots []string, started time.Time, path string) []byte {
	const limit = 20 << 20
	if !filepath.IsAbs(path) {
		path = filepath.Join(roots[0], path)
	}
	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		f, err := os.OpenInRoot(root, rel)
		if err != nil {
			continue
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > limit || info.ModTime().Before(started) {
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil || len(data) > limit {
			return nil
		}
		return data
	}
	return nil
}
