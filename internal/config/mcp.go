package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// MCPAllowedName is the file of the coding agents the user let act
// without asking until revoked (Options › MCP): their MCP client names,
// with when. It is this computer's own, as the mcp setting is, and not
// synced.
const MCPAllowedName = "mcp-allowed.json"

func mcpAllowedPath() string { return filepath.Join(Dir(), MCPAllowedName) }

// LoadMCPAllowed reads the agents allowed always; none when there is no
// file or it does not parse, which only means they are asked again.
func LoadMCPAllowed() map[string]time.Time {
	m := map[string]time.Time{}
	if data, err := os.ReadFile(mcpAllowedPath()); err == nil {
		json.Unmarshal(data, &m)
	}
	return m
}

// SaveMCPAllowed writes them, replacing the file at once.
func SaveMCPAllowed(m map[string]time.Time) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(mcpAllowedPath(), append(data, '\n'))
}
