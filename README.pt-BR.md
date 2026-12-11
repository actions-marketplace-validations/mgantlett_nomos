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

## Suporte ao português do Brasil (`--lang pt-br`, `NOMOS_LANG`, `nomos.yaml`)

O Nomos mantém verbos de CLI (`verify`, `init`, `xray`), códigos de erro (`ERR_*`), chaves de `nomos.yaml` e diretivas de agente em inglês ASCII para garantir previsibilidade de scripts e agentes. As mensagens voltadas ao usuário seguem a precedência determinística:

1. **Flag CLI:** `nomos --lang pt-br --help` ou `nomos verify --lang pt-br`
2. **Variável de ambiente:** `NOMOS_LANG=pt-br nomos --help`
3. **Configuração do repositório (`nomos.yaml`):** defina `locale: pt-br` na raiz de `nomos.yaml`
4. **Padrão de fallback:** `en` (inglês)

---

## As Sete Leis do Nomos (42 barreiras determinísticas de qualidade)

| Lei | Nome | Garantia arquitetural |
| :---: | :--- | :--- |
| **1** | **Inversão de Núcleo Duplo** | O núcleo em Go governa o estado da fase; o agente atua sob controle indireto. |
| **2** | **Prova Não Verbal** | Todo merge exige passagem nas `42/42` barreiras e testes `@verifies TC-*`. |
| **3** | **Worktree Hermético** | A branch `main` permanece somente leitura; alterações isolam-se em `branch` ou `worktree`. |
| **4** | **Fonte Única de Verdade (SSoT)** | Contratos Go, `nomos.schema.json` e catálogos `i18n` mantêm paridade estrita. |
| **5** | **Zero Caminhos Fixos** | Caminhos resolvem-se dinamicamente sem literais de estação de trabalho no código. |
| **6** | **Singularidade Canônica** | Zero aliases de CLI, especificações duplicadas ou links simbólicos (symlinks). |
| **7** | **Pré-Voo Fail-Closed** | Violações de limites de pacote, segredos ou desvios de contrato interrompem a execução. |

---

## Escalonamento progressivo (`--ci`, `--worktrees`)

- **Provas de PR em CI (`nomos init --ci`):** gera workflows offline para GitHub Actions e GitLab CI com relatórios OASIS SARIF 2.1.0 e provas de mutação (`nomos verify --pr --mutate-diff`).
- **Worktrees paralelos isolados (`nomos init --worktrees`):** ativa diretórios `git worktree` separados, detecção de colisão de símbolos (`MTPO`) e separação entre especificações (`INT-*`) e código (`SUB-*`).
- **Memória episódica com recibos (`nomos mem`):** grava padrões e armadilhas verificadas em SQLite local (`mneme.db`) e expõe consultas via `nomos mcp`.
