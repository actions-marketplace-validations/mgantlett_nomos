# Nomos (Νόμος) - Documentação em Português do Brasil (PT-BR)

> Versão em inglês: [README.md](README.md) · Polonês: [README.pl.md](README.pl.md) · Glossário e contrato de idioma: [intent/i18n/glossary.pt-br.yaml](intent/i18n/glossary.pt-br.yaml)

**Agentes adivinham; o Git não pode. Substrato determinístico de execução em Go sob licença Apache 2.0 entre seu agente de código e o repositório Git (0 tokens LLM).**

**Nomos** é um único binário estático em Go (`Apache 2.0`, `0` tokens LLM, sem conta na nuvem) posicionado sob qualquer agente de programação (**Claude Code**, **Cursor**, **OpenCode**, **Codex**, **Gemini CLI**, **Antigravity**, **Windsurf**, **VS Code / Copilot**, além de proteção via hooks Git para **Aider**). Em 30 segundos, ele trava a dívida legada do Dia 0, bloqueia enfraquecimento de testes, stubs vazios e vazamentos de segredos em `24ms`, e escala para provas de mutação em CI ou `worktree` Git isolados conforme o raio de impacto cresce.

---

## Início rápido em 30 segundos (Day-0)

```bash
# 1. Instale o binário estático (Linux, macOS, WSL2):
curl -fsSL https://sophialabs.ca/install | bash

# 2. Analise o repositório em modo somente leitura (0 gravações em disco):
cd seu-projeto && nomos xray .

# 3. Inicialize a proteção de branch, baseline e hooks do agente (ou --local para teste sem rastro):
nomos init

# 4. Trabalhe normalmente em branches feat/*:
git switch -c feat/auth
```

---

## 5 Blocos Modulares (Use 1 Isoladamente ou Combine os 5)

| Bloco | Comando | O que resolve |
| :--- | :--- | :--- |
| **1. Scanner X-Ray** (`xray`) | `nomos xray . [--json \| --sarif]` | Análise somente leitura em 12 linguagens (`0` gravações), pontos críticos e deriva de instruções |
| **2. Motor de Provas e Recibos** (`verify`) | `nomos verify [--pr --json]` / `--check-receipt` | `58` barreiras determinísticas AST/segurança, recibos PR `SHA-256` (`~1 KB`) e verificação offline em `~2ms` |
| **3. Proteção de Branch e Agente** (`init`) | `nomos init [--local]` / `nomos status` | Congela dívida legada em `nomos.baseline.json`, protege `feat/*` e aplica airlock de `~4ms` |
| **4. Memória do Projeto e MCP** (`mem`, `mcp`) | `nomos mcp` / `nomos mem recall` | Lições verificadas em SQLite local (`mneme.db`) e servidor MCP JSON-RPC 2.0 somente leitura |
| **5. Worktrees Paralelos** (`task`) | `nomos init --worktrees` | Sandboxes `git worktree` opcionais e radar de colisão de símbolos para agentes concorrentes |

---

## Suporte ao português do Brasil (`--lang pt-br`, `NOMOS_LANG`, `nomos.yaml`)

O Nomos mantém verbos de CLI (`verify`, `init`, `xray`), códigos de erro (`ERR_*`), chaves de `nomos.yaml` e diretivas de agente em inglês ASCII para garantir previsibilidade de scripts e agentes. As mensagens voltadas ao usuário seguem a precedência determinística:

1. **Flag CLI:** `nomos --lang pt-br --help` ou `nomos verify --lang pt-br`
2. **Variável de ambiente:** `NOMOS_LANG=pt-br nomos --help`
3. **Configuração do repositório (`nomos.yaml`):** defina `locale: pt-br` na raiz de `nomos.yaml`
4. **Padrão de fallback:** `en` (inglês)

---

## As Sete Leis do Nomos (58 barreiras determinísticas de qualidade)

| Lei | Nome | Garantia arquitetural |
| :---: | :--- | :--- |
| **1** | **Inversão de Núcleo Duplo** | O núcleo em Go governa o estado da fase; o agente atua sob controle indireto. |
| **2** | **Prova Não Verbal** | Todo merge exige passagem nas `58/58` barreiras e testes `@verifies TC-*`. |
| **3** | **Worktree Hermético** | A branch `main` permanece somente leitura; alterações isolam-se em `branch` ou `worktree`. |
| **4** | **Fonte Única de Verdade (SSoT)** | Contratos Go, `nomos.schema.json` e catálogos `i18n` mantêm paridade estrita. |
| **5** | **Zero Caminhos Fixos** | Caminhos resolvem-se dinamicamente sem literais de estação de trabalho no código. |
| **6** | **Singularidade Canônica** | Zero aliases de CLI, especificações duplicadas ou links simbólicos (symlinks). |
| **7** | **Pré-Voo Fail-Closed** | Violações de limites de pacote, segredos ou desvios de contrato interrompem a execução. |

---

## Contratos de Plug-In e Escalonamento Progressivo (`--ci`, `--worktrees`)

- **Provas de PR em CI e Integrações (`nomos verify --pr --json`, `--check-receipt`):** gera recibos PR `SHA-256` (`~1 KB`), valida offline em `~2ms` (`nomos verify --check-receipt <arquivo|-> --expect-commit <sha>`) ou pelo pacote Go stdlib puro ([`substrate/pkg/receipt`](substrate/pkg/receipt/receipt.go)), além de workflows offline para GitHub Actions / GitLab CI (`nomos init --ci`, SARIF 2.1.0, `--mutate-diff`).
- **Worktrees paralelos isolados (`nomos init --worktrees`):** ativa diretórios `git worktree` separados, detecção de colisão de símbolos (`MTPO`) e separação entre especificações (`INT-*`) e código (`SUB-*`).
- **Memória do projeto e plug-in MCP (`nomos mem`, `nomos mcp`):** grava padrões e armadilhas verificadas em SQLite local (`mneme.db`) e expõe consultas via `nomos mcp`.
