# Changelog

## 4.36.1

- Canonicalized extension package slug to `sophialabs.nomos-cli` (matching PyPI `nomos-cli`) for Visual Studio Marketplace and Open VSX publishing.

## 4.36.0

- Added native VS Code 1.148 `mcpServerDefinitionProviders` (`nomos.mcp`) to auto-register the read-only `nomos mcp` stdio server with zero manual `.vscode/mcp.json` editing.
- Added `"extensionKind": ["workspace", "ui"]` and Dev Container binary path fallback for Automatic Ubuntu Dev Containers and Remote hosts.
- Added `Nomos: Initialize VS Code Agent Hooks` (`nomos init --agents vscode`) wiring `.github/hooks/nomos.json` alongside MCP Agent Skill (`nomos://skill`) and read-only Fullscreen MCP App (`ui://nomos/xray`) support.

## 4.34.1

- Initial Apache-2.0 VS Code and Open VSX release (`sophialabs.nomos`).
- Added status bar AI Hangover Score, sub-15ms on-save `--fast-file` diagnostics, 42-gate `--sarif` workspace verification, stealth `nomos init --local`, and SHA-256 verified on-demand binary provisioning.
