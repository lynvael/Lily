package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
)

const (
	// MCPServerStdio runs a local MCP server over stdio.
	MCPServerStdio = "stdio"
	// MCPServerHTTP connects to a Streamable HTTP MCP endpoint.
	MCPServerHTTP = "http"

	maxMCPConfigFileBytes  = 1 << 20
	maxMCPServers          = 32
	maxMCPServerIDBytes    = 32
	maxMCPCommandBytes     = 1024
	maxMCPArgBytes         = 4 << 10
	maxMCPArgs             = 64
	maxMCPEnvEntries       = 64
	maxMCPEnvKeyBytes      = 128
	maxMCPEnvValueBytes    = 8 << 10
	maxMCPHeaders          = 64
	maxMCPHeaderValueBytes = 8 << 10
	maxMCPURLBytes         = 2048
)

var mcpServerIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)
var mcpEnvKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var reservedMCPHeaders = map[string]struct{}{
	"accept":               {},
	"accept-encoding":      {},
	"connection":           {},
	"content-length":       {},
	"content-type":         {},
	"host":                 {},
	"keep-alive":           {},
	"last-event-id":        {},
	"mcp-protocol-version": {},
	"mcp-session-id":       {},
	"proxy-connection":     {},
	"te":                   {},
	"trailer":              {},
	"transfer-encoding":    {},
	"upgrade":              {},
}

// MCPServerEntry is one configured MCP server; Server is nil when the entry
// is invalid and Err carries the sanitized reason.
type MCPServerEntry struct {
	ID     string
	Server *MCPServer
	Err    error
}

// MCPServer is a validated, normalized MCP server definition. Its fields are
// unexported so accidental formatting cannot reveal configured env or headers.
type MCPServer struct {
	serverType  string
	command     string
	args        []string
	env         map[string]string
	url         string
	headers     map[string]string
	fingerprint string
}

func (s *MCPServer) Type() string        { return s.serverType }
func (s *MCPServer) Command() string     { return s.command }
func (s *MCPServer) URL() string         { return s.url }
func (s *MCPServer) Fingerprint() string { return s.fingerprint }

func (s *MCPServer) Args() []string {
	out := make([]string, len(s.args))
	copy(out, s.args)
	return out
}

func (s *MCPServer) Env() map[string]string     { return copyStringMap(s.env) }
func (s *MCPServer) Headers() map[string]string { return copyStringMap(s.headers) }

func (s *MCPServer) EnvKeys() []string    { return sortedKeys(s.env) }
func (s *MCPServer) HeaderKeys() []string { return sortedKeys(s.headers) }

func (s *MCPServer) String() string {
	if s == nil {
		return "<nil mcp server>"
	}
	return fmt.Sprintf("config.MCPServer{type:%s secrets:redacted}", s.serverType)
}

func (s *MCPServer) GoString() string { return s.String() }

func copyStringMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// LoadMCPServers reads mcpServers fresh from the configured config.json path.
// A missing config file or missing mcpServers key yields an empty list; a
// per-server validation failure is reported on its entry.
func LoadMCPServers() ([]MCPServerEntry, error) {
	path, err := ConfigFilePath()
	if err != nil {
		return nil, err
	}
	return loadMCPServers(path)
}

func loadMCPServers(path string) ([]MCPServerEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []MCPServerEntry{}, nil
		}
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	if len(data) > maxMCPConfigFileBytes {
		return nil, fmt.Errorf("config: %s exceeds %d bytes", path, maxMCPConfigFileBytes)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if root == nil {
		return nil, fmt.Errorf("config: parse %s: expected JSON object", path)
	}
	rawServers, ok := root["mcpServers"]
	if !ok || len(bytes.TrimSpace(rawServers)) == 0 || bytes.Equal(bytes.TrimSpace(rawServers), []byte("null")) {
		return []MCPServerEntry{}, nil
	}
	var serverMap map[string]json.RawMessage
	if err := json.Unmarshal(rawServers, &serverMap); err != nil {
		return nil, fmt.Errorf("config: mcpServers: expected JSON object")
	}
	if len(serverMap) > maxMCPServers {
		return nil, fmt.Errorf("config: mcpServers: at most %d servers", maxMCPServers)
	}
	ids := make([]string, 0, len(serverMap))
	for id := range serverMap {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	entries := make([]MCPServerEntry, 0, len(ids))
	for _, id := range ids {
		entry := MCPServerEntry{ID: id}
		if err := validateMCPServerID(id); err != nil {
			entry.Err = err
			entries = append(entries, entry)
			continue
		}
		server, err := parseMCPServer(serverMap[id])
		if err != nil {
			entry.Err = fmt.Errorf("config: mcp server %q: %w", id, err)
		} else {
			entry.Server = server
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

type rawMCPServer struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

func parseMCPServer(raw json.RawMessage) (*MCPServer, error) {
	var value rawMCPServer
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("invalid server object")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("invalid server object")
	}
	switch value.Type {
	case MCPServerStdio:
		return normalizeStdioServer(value)
	case MCPServerHTTP:
		return normalizeHTTPServer(value)
	default:
		return nil, fmt.Errorf("unsupported type %q", value.Type)
	}
}

func normalizeStdioServer(value rawMCPServer) (*MCPServer, error) {
	if value.URL != "" || len(value.Headers) > 0 {
		return nil, fmt.Errorf("stdio server does not accept url or headers")
	}
	command := strings.TrimSpace(value.Command)
	if command == "" {
		return nil, fmt.Errorf("command is required")
	}
	if len(command) > maxMCPCommandBytes {
		return nil, fmt.Errorf("command exceeds %d bytes", maxMCPCommandBytes)
	}
	if strings.ContainsRune(command, 0) {
		return nil, fmt.Errorf("command contains a NUL byte")
	}
	if len(value.Args) > maxMCPArgs {
		return nil, fmt.Errorf("args: at most %d entries", maxMCPArgs)
	}
	args := make([]string, len(value.Args))
	for i, arg := range value.Args {
		if len(arg) > maxMCPArgBytes {
			return nil, fmt.Errorf("arg %d exceeds %d bytes", i, maxMCPArgBytes)
		}
		if strings.ContainsRune(arg, 0) {
			return nil, fmt.Errorf("arg %d contains a NUL byte", i)
		}
		args[i] = arg
	}
	env, err := validateStringMap("env", value.Env, maxMCPEnvEntries, maxMCPEnvValueBytes, validateEnvKey)
	if err != nil {
		return nil, err
	}
	server := &MCPServer{
		serverType: MCPServerStdio,
		command:    command,
		args:       args,
		env:        env,
	}
	if err := server.computeFingerprint(); err != nil {
		return nil, err
	}
	return server, nil
}

func normalizeHTTPServer(value rawMCPServer) (*MCPServer, error) {
	if value.Command != "" || len(value.Args) > 0 || len(value.Env) > 0 {
		return nil, fmt.Errorf("http server does not accept command, args or env")
	}
	rawURL := strings.TrimSpace(value.URL)
	if rawURL == "" {
		return nil, fmt.Errorf("url is required")
	}
	if len(rawURL) > maxMCPURLBytes {
		return nil, fmt.Errorf("url exceeds %d bytes", maxMCPURLBytes)
	}
	normalizedURL, err := normalizeMCPURL(rawURL)
	if err != nil {
		return nil, err
	}
	rawHeaders, err := validateStringMap("headers", value.Headers, maxMCPHeaders, maxMCPHeaderValueBytes, validateHeaderKey)
	if err != nil {
		return nil, err
	}
	headers := make(map[string]string, len(rawHeaders))
	for key, headerValue := range rawHeaders {
		if _, reserved := reservedMCPHeaders[strings.ToLower(key)]; reserved {
			return nil, fmt.Errorf("header %q is managed by the MCP transport", key)
		}
		canonical := http.CanonicalHeaderKey(key)
		if _, duplicate := headers[canonical]; duplicate {
			return nil, fmt.Errorf("header %q is specified more than once", canonical)
		}
		headers[canonical] = headerValue
	}
	server := &MCPServer{
		serverType: MCPServerHTTP,
		url:        normalizedURL,
		headers:    headers,
	}
	if err := server.computeFingerprint(); err != nil {
		return nil, err
	}
	return server, nil
}

func normalizeMCPURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("url is invalid")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", fmt.Errorf("url scheme must be https")
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return "", fmt.Errorf("url host is required")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("url must not contain credentials")
	}
	if parsed.Fragment != "" {
		return "", fmt.Errorf("url must not contain a fragment")
	}
	if scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
		return "", fmt.Errorf("http is allowed only for loopback hosts")
	}
	hostname := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	host := hostname
	if port != "" {
		host = net.JoinHostPort(hostname, port)
	} else if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	normalized := &url.URL{
		Scheme:   scheme,
		Host:     host,
		Path:     parsed.Path,
		RawPath:  parsed.RawPath,
		RawQuery: parsed.RawQuery,
	}
	if normalized.Path == "" {
		normalized.Path = "/"
	}
	return normalized.String(), nil
}

func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validateStringMap(
	name string,
	values map[string]string,
	maxEntries, maxValueBytes int,
	validateKey func(string) error,
) (map[string]string, error) {
	if len(values) > maxEntries {
		return nil, fmt.Errorf("%s: at most %d entries", name, maxEntries)
	}
	out := make(map[string]string, len(values))
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := validateKey(key); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		value := values[key]
		if len(value) > maxValueBytes {
			return nil, fmt.Errorf("%s %q exceeds %d bytes", name, key, maxValueBytes)
		}
		if strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("%s %q contains a NUL byte", name, key)
		}
		if name == "headers" {
			if err := validateHeaderValue(value); err != nil {
				return nil, fmt.Errorf("%s %q %w", name, key, err)
			}
			value = strings.TrimSpace(value)
		}
		out[key] = value
	}
	return out, nil
}

func validateEnvKey(key string) error {
	if len(key) > maxMCPEnvKeyBytes {
		return fmt.Errorf("key exceeds %d bytes", maxMCPEnvKeyBytes)
	}
	if !mcpEnvKeyPattern.MatchString(key) {
		return fmt.Errorf("key %q is not a valid environment variable name", key)
	}
	return nil
}

func validateHeaderKey(key string) error {
	if key == "" {
		return fmt.Errorf("header name is empty")
	}
	for _, r := range key {
		if !isHTTPTokenByte(byte(r)) || r > 0x7f {
			return fmt.Errorf("header name %q is invalid", key)
		}
	}
	return nil
}

func validateHeaderValue(value string) error {
	for i := 0; i < len(value); i++ {
		b := value[i]
		if b == '\r' || b == '\n' {
			return fmt.Errorf("contains a line break")
		}
		if b < 0x20 && b != '\t' || b == 0x7f {
			return fmt.Errorf("contains a control character")
		}
	}
	return nil
}

func isHTTPTokenByte(b byte) bool {
	if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' {
		return true
	}
	switch b {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	default:
		return false
	}
}

func validateMCPServerID(id string) error {
	if len(id) > maxMCPServerIDBytes {
		return fmt.Errorf("invalid server id: exceeds %d bytes", maxMCPServerIDBytes)
	}
	if !mcpServerIDPattern.MatchString(id) {
		return fmt.Errorf("invalid server id %q", id)
	}
	return nil
}

func (s *MCPServer) computeFingerprint() error {
	payload := struct {
		Version int               `json:"version"`
		Type    string            `json:"type"`
		Command string            `json:"command,omitempty"`
		Args    []string          `json:"args,omitempty"`
		Env     map[string]string `json:"env,omitempty"`
		URL     string            `json:"url,omitempty"`
		Headers map[string]string `json:"headers,omitempty"`
	}{
		Version: 1,
		Type:    s.serverType,
		Command: s.command,
		Args:    s.args,
		Env:     s.env,
		URL:     s.url,
		Headers: s.headers,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("fingerprint config: %w", err)
	}
	sum := sha256.Sum256(encoded)
	s.fingerprint = hex.EncodeToString(sum[:])
	return nil
}
