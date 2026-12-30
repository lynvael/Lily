package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lynvael/Lily/internal/platform/config"
)

var (
	errMCPCommandNotFound = errors.New("mcp: command not found")
	errMCPRedirectBlocked = errors.New("mcp: redirects are not allowed")
)

const (
	mcpConnectTimeout        = 15 * time.Second
	mcpListToolsTimeout      = 20 * time.Second
	mcpCallTimeout           = 60 * time.Second
	mcpCloseSessionTimeout   = 5 * time.Second
	mcpMaxToolsPerServer     = 128
	mcpMaxDescriptionBytes   = 8 << 10
	mcpMaxTitleBytes         = 256
	mcpMaxSchemaBytes        = 64 << 10
	mcpMaxToolResultBytes    = 64 << 10
	mcpMaxErrorBytes         = 512
	mcpMaxEventSize          = 1 << 20
	mcpMaxHTTPResponseBytes  = 4 << 20
	mcpMaxToolNameBytes      = 128
	mcpMaxProviderToolName   = 64
	mcpMaxToolArgumentsBytes = 1 << 20
)

var mcpStdioEnvAllowlistUnix = map[string]struct{}{
	"PATH": {}, "HOME": {}, "USER": {}, "TMPDIR": {}, "TEMP": {}, "TMP": {}, "LANG": {}, "LC_ALL": {},
}

var mcpStdioEnvAllowlistWindows = map[string]struct{}{
	"PATH": {}, "PATHEXT": {}, "SYSTEMROOT": {}, "WINDIR": {}, "COMSPEC": {},
	"TEMP": {}, "TMP": {}, "USERPROFILE": {}, "APPDATA": {}, "LOCALAPPDATA": {},
	"HOMEDRIVE": {}, "HOMEPATH": {}, "OS": {}, "NUMBER_OF_PROCESSORS": {},
	"PROCESSOR_ARCHITECTURE": {},
}

func minimalMCPEnvironment(base []string, configured map[string]string, goos string) []string {
	allow := mcpStdioEnvAllowlistUnix
	names := make(map[string]string)
	keyFor := func(key string) string {
		if goos == "windows" {
			return strings.ToUpper(key)
		}
		return key
	}
	if goos == "windows" {
		allow = mcpStdioEnvAllowlistWindows
	}
	for _, entry := range base {
		key, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		canonical := keyFor(key)
		if _, allowed := allow[canonical]; !allowed {
			continue
		}
		if _, exists := names[canonical]; !exists {
			names[canonical] = key + "=" + value
		}
	}
	configuredKeys := make([]string, 0, len(configured))
	for key := range configured {
		configuredKeys = append(configuredKeys, key)
	}
	sort.Strings(configuredKeys)
	for _, key := range configuredKeys {
		canonical := keyFor(key)
		names[canonical] = key + "=" + configured[key]
	}
	keys := make([]string, 0, len(names))
	for key := range names {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, names[key])
	}
	return out
}

type mcpHeadersTransport struct {
	base    http.RoundTripper
	headers http.Header
}

func (t *mcpHeadersTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	for key, values := range t.headers {
		clone.Header.Del(key)
		for _, value := range values {
			clone.Header.Add(key, value)
		}
	}
	return t.base.RoundTrip(clone)
}

type mcpResponseLimitTransport struct {
	base  http.RoundTripper
	limit int64
}

func (t *mcpResponseLimitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil || resp == nil || resp.Body == nil {
		return resp, err
	}
	resp.Body = &mcpLimitedReadCloser{body: resp.Body, remaining: t.limit}
	return resp, nil
}

type mcpLimitedReadCloser struct {
	body      io.ReadCloser
	remaining int64
}

func (r *mcpLimitedReadCloser) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, fmt.Errorf("mcp: response exceeded %d bytes", mcpMaxHTTPResponseBytes)
	}
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.body.Read(p)
	r.remaining -= int64(n)
	return n, err
}

func (r *mcpLimitedReadCloser) Close() error { return r.body.Close() }

func newMCPHTTPClient(spec *config.MCPServer) *http.Client {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.ResponseHeaderTimeout = 30 * time.Second
	base.TLSHandshakeTimeout = 10 * time.Second
	base.IdleConnTimeout = 30 * time.Second
	base.MaxIdleConns = 4
	base.MaxIdleConnsPerHost = 4
	base.DisableKeepAlives = true
	headers := http.Header{}
	for key, value := range spec.Headers() {
		headers.Set(key, value)
	}
	var transport http.RoundTripper = &mcpResponseLimitTransport{
		base:  base,
		limit: mcpMaxHTTPResponseBytes,
	}
	if len(headers) > 0 {
		transport = &mcpHeadersTransport{base: transport, headers: headers}
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errMCPRedirectBlocked
		},
	}
}

func newMCPClient() *mcpsdk.Client {
	return mcpsdk.NewClient(
		&mcpsdk.Implementation{Name: "Lily", Version: "1.0.0"},
		&mcpsdk.ClientOptions{
			Logger:       slog.New(slog.DiscardHandler),
			Capabilities: &mcpsdk.ClientCapabilities{},
		},
	)
}

func connectMCPSession(
	processCtx context.Context,
	timeout time.Duration,
	spec *config.MCPServer,
) (*mcpsdk.ClientSession, error) {
	var transport mcpsdk.Transport
	switch spec.Type() {
	case config.MCPServerStdio:
		command := spec.Command()
		resolved, err := exec.LookPath(command)
		if err != nil {
			return nil, errMCPCommandNotFound
		}
		cmd := exec.CommandContext(processCtx, resolved, spec.Args()...)
		cmd.Env = minimalMCPEnvironment(os.Environ(), spec.Env(), runtime.GOOS)
		cmd.Stderr = nil
		transport = &mcpsdk.CommandTransport{Command: cmd, TerminateDuration: mcpCloseSessionTimeout}
	case config.MCPServerHTTP:
		transport = &mcpsdk.StreamableClientTransport{
			Endpoint:             spec.URL(),
			HTTPClient:           newMCPHTTPClient(spec),
			MaxRetries:           -1,
			DisableStandaloneSSE: true,
			MaxEventSize:         mcpMaxEventSize,
		}
	default:
		return nil, fmt.Errorf("mcp: unsupported server type")
	}
	connectCtx, cancel := context.WithTimeout(processCtx, timeout)
	defer cancel()
	session, err := newMCPClient().Connect(connectCtx, transport, nil)
	if err != nil {
		return nil, err
	}
	return session, nil
}

type mcpRawTool struct {
	name        string
	title       string
	description string
	parameters  json.RawMessage
}

func listMCPTools(ctx context.Context, session *mcpsdk.ClientSession) ([]mcpRawTool, error) {
	tools := make([]mcpRawTool, 0)
	seen := make(map[string]struct{})
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return nil, err
		}
		if len(tools) >= mcpMaxToolsPerServer {
			return nil, fmt.Errorf("mcp: tool limit exceeded")
		}
		raw, ok := convertMCPTool(tool)
		if !ok {
			continue
		}
		if _, duplicate := seen[raw.name]; duplicate {
			continue
		}
		seen[raw.name] = struct{}{}
		tools = append(tools, raw)
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].name < tools[j].name })
	return tools, nil
}

func convertMCPTool(tool *mcpsdk.Tool) (mcpRawTool, bool) {
	if tool == nil {
		return mcpRawTool{}, false
	}
	name := tool.Name
	if name == "" || len(name) > mcpMaxToolNameBytes || !utf8.ValidString(name) {
		return mcpRawTool{}, false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return mcpRawTool{}, false
		}
	}
	schema := json.RawMessage(`{"type":"object"}`)
	if tool.InputSchema != nil {
		encoded, err := json.Marshal(tool.InputSchema)
		if err != nil || len(encoded) > mcpMaxSchemaBytes || !json.Valid(encoded) {
			return mcpRawTool{}, false
		}
		trimmed := strings.TrimSpace(string(encoded))
		if !strings.HasPrefix(trimmed, "{") {
			return mcpRawTool{}, false
		}
		schema = encoded
	}
	return mcpRawTool{
		name:        name,
		title:       clipUTF8(tool.Title, mcpMaxTitleBytes),
		description: clipUTF8(tool.Description, mcpMaxDescriptionBytes),
		parameters:  schema,
	}, true
}

func mcpToolName(serverID, rawName string, reserved map[string]struct{}) string {
	sum := sha256.Sum256([]byte(serverID + "\x00" + rawName))
	hash := hex.EncodeToString(sum[:])
	sanitized := sanitizeMCPToolName(rawName)
	prefix := "mcp__" + serverID + "__"
	suffix := "_" + hash[:8]
	available := mcpMaxProviderToolName - len(prefix) - len(suffix)
	if available < 1 {
		return avoidReservedMCPToolName("mcp__"+hash[:24], hash, reserved)
	}
	if len(sanitized) > available {
		sanitized = sanitized[:available]
	}
	candidate := prefix + sanitized + suffix
	return avoidReservedMCPToolName(candidate, hash, reserved)
}

func sanitizeMCPToolName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "tool"
	}
	return b.String()
}

func avoidReservedMCPToolName(candidate, hash string, reserved map[string]struct{}) string {
	if _, taken := reserved[candidate]; !taken {
		return candidate
	}
	for attempt := 0; ; attempt++ {
		sum := sha256.Sum256([]byte(hash + ":" + strconv.Itoa(attempt)))
		encoded := hex.EncodeToString(sum[:])
		candidate = "mcp__" + encoded[:min(len(encoded), mcpMaxProviderToolName-len("mcp__"))]
		if _, taken := reserved[candidate]; !taken {
			return candidate
		}
	}
}

func safeMCPEndpoint(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func cleanLocalMCPError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', '\t':
			return ' '
		default:
			if r < 0x20 || r == 0x7f {
				return -1
			}
			return r
		}
	}, err.Error())
	message = strings.TrimSpace(message)
	if message == "" {
		return "mcp: request failed"
	}
	return clipUTF8(message, mcpMaxErrorBytes)
}

func mcpConnectErrorCategory(err error) string {
	switch {
	case errors.Is(err, errMCPCommandNotFound):
		return errMCPCommandNotFound.Error()
	case errors.Is(err, errMCPRedirectBlocked):
		return errMCPRedirectBlocked.Error()
	case errors.Is(err, context.Canceled):
		return "mcp: connection canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "mcp: connection timed out"
	default:
		return "mcp: connection failed"
	}
}

func mcpListErrorCategory(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "mcp: tool listing canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "mcp: tool listing timed out"
	default:
		return "mcp: tool listing failed"
	}
}

func mcpCallErrorCategory(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "mcp: tool call canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "mcp: tool call timed out"
	default:
		return "mcp: tool call failed"
	}
}

func clipUTF8(value string, maxBytes int) string {
	if maxBytes <= 0 || len(value) <= maxBytes {
		return value
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}

func mcpCallResultContent(result *mcpsdk.CallToolResult) string {
	if result == nil {
		return ""
	}
	parts := make([]string, 0, len(result.Content))
	for _, content := range result.Content {
		switch value := content.(type) {
		case *mcpsdk.TextContent:
			if value != nil {
				parts = append(parts, value.Text)
			}
		case *mcpsdk.ImageContent:
			if value != nil {
				parts = append(parts, fmt.Sprintf("[image content omitted: %s]", clipUTF8(value.MIMEType, 64)))
			}
		case *mcpsdk.AudioContent:
			if value != nil {
				parts = append(parts, fmt.Sprintf("[audio content omitted: %s]", clipUTF8(value.MIMEType, 64)))
			}
		case *mcpsdk.ResourceLink:
			if value != nil {
				summary, err := json.Marshal(struct {
					Type string `json:"type"`
					Name string `json:"name,omitempty"`
					URI  string `json:"uri,omitempty"`
				}{Type: "resource_link", Name: value.Name, URI: value.URI})
				if err != nil {
					parts = append(parts, "[resource link content omitted]")
				} else {
					parts = append(parts, string(summary))
				}
			}
		case *mcpsdk.EmbeddedResource:
			parts = append(parts, "[embedded resource content omitted]")
		default:
			parts = append(parts, "[unsupported content omitted]")
		}
	}
	if len(parts) == 0 && result.StructuredContent != nil {
		encoded, err := json.Marshal(result.StructuredContent)
		if err == nil {
			parts = append(parts, string(encoded))
		}
	}
	content := strings.Join(parts, "\n")
	if len(content) > mcpMaxToolResultBytes {
		content = clipUTF8(content, mcpMaxToolResultBytes) + "\n[truncated]"
	}
	return content
}
