# Nomos (Νόμος) - Dokumentacja po polsku (PL)

> Wersja angielska: [README.md](README.md) · Portugalski (BR): [README.pt-BR.md](README.pt-BR.md) · Słownik i reguły lokalizacji: [intent/i18n/glossary.pl.yaml](intent/i18n/glossary.pl.yaml)

**Agenci zgadują; Git nie może. Deterministyczna warstwa wykonawcza w Go na licencji Apache 2.0 między agentem programistycznym a repozytorium Git (0 tokenów LLM).**

**Nomos** to pojedynczy statyczny plik binarny Go (`Apache 2.0`, `0` tokenów LLM, bez konta w chmurze) umieszczony pod dowolnym agentem programistycznym (**Claude Code**, **Cursor**, **OpenCode**, **Codex**, **Gemini CLI**, **Antigravity**, **Windsurf**, **VS Code / Copilot**, a przez hooki Git także **Aider**). W 30 sekund blokuje istniejący dług techniczny na starcie, zatrzymuje osłabianie testów, puste stuby i wycieki sekretów w `24ms`, a po przekroczeniu większego promienia rażenia pozwala włączyć dowody mutacyjne CI lub izolowane `worktree` Git.

---

## Szybki start w 30 sekund (Day-0)

```bash
# 1. Zainstaluj statyczny plik binarny (Linux, macOS, WSL2):
curl -fsSL https://sophialabs.ca/install | bash

# 2. Przeskanuj repozytorium w trybie tylko do odczytu (0 zapisów na dysk):
cd twoj-projekt && nomos xray .

# 3. Zainicjuj Branch Guard, baseline oraz hooki agenta (lub --local dla próby bez śladu):
nomos init

# 4. Pracuj normalnie na gałęziach feat/*:
git switch -c feat/auth
```

---

## 5 Komponowalnych Modułów (Użyj 1 lub Wszystkich 5)

| Moduł | Polecenie | Zastosowanie |
| :--- | :--- | :--- |
| **1. Skaner X-Ray** (`xray`) | `nomos xray . [--json \| --sarif]` | Bezinwazyjny skan 12 języków (`0` zapisów), wykrywanie punktów zapalnych i dryfu instrukcji |
| **2. Bramki i Potwierdzenia PR** (`verify`) | `nomos verify [--pr --json]` / `--check-receipt` | `58` deterministycznych bramek AST/bezpieczeństwa, potwierdzenia PR `SHA-256` (`~1 KB`) i weryfikacja offline `~2ms` |
| **3. Ochrona Branchy i Agentów** (`init`) | `nomos init [--local]` / `nomos status` | Blokuje dług bazowy w `nomos.baseline.json`, uruchamia ochronę `feat/*` i airlock `~4ms` |
| **4. Pamięć Projektu i MCP** (`mem`, `mcp`) | `nomos mcp` / `nomos mem recall` | Zweryfikowane lekcje w lokalnym SQLite (`mneme.db`) i serwer MCP JSON-RPC 2.0 tylko do odczytu |
| **5. Opcjonalne Worktree** (`task`) | `nomos init --worktrees` | Izolowane katalogi `git worktree` oraz wykrywanie kolizji symboli dla równoległych agentów |

---

## Obsługa języka polskiego (`--lang pl`, `NOMOS_LANG`, `nomos.yaml`)

Nomos zachowuje nazwy poleceń CLI (`verify`, `init`, `xray`), kody błędów (`ERR_*`), klucze `nomos.yaml` oraz dyrektywy agenta w języku angielskim dla pełnej stabilności narzędzi i parserów. Komunikaty dla użytkownika obsługują kolejność pierwszeństwa:

1. **Flaga CLI:** `nomos --lang pl --help` lub `nomos verify --lang pl`
2. **Zmienna środowiskowa:** `NOMOS_LANG=pl nomos --help`
3. **Konfiguracja repozytorium (`nomos.yaml`):** ustaw `locale: pl` na poziomie głównym pliku `nomos.yaml`
4. **Domyślne zapasowe:** `en` (angielski)

---

## Siedem Praw Nomos (58 deterministycznych bramek jakości)

| Prawo | Nazwa | Gwarancja architektoniczna |
| :---: | :--- | :--- |
| **1** | **Inwersja Podwójnego Rdzenia** | Rdzeń Go zarządza stanem fazy; agent działa pod kontrolą pośrednią. |
| **2** | **Dowód Pozawerbalny** | Każde scalenie wymaga przejścia `58/58` bramek i testów `@verifies TC-*`. |
| **3** | **Hermetyczne Worktree** | Gałąź `main` pozostaje tylko do odczytu; zmiany izolują `branch` lub `worktree`. |
| **4** | **Jedno Źródło Prawdy (SSoT)** | Kontrakty Go, `nomos.schema.json` oraz katalogi `i18n` zachowują ścisłą zgodność. |
| **5** | **Zakaz Ścieżek Zakodowanych** | Ścieżki rozwiązują się dynamicznie bez dosłownych ścieżek stacji roboczej. |
| **6** | **Osobliwość Kanoniczna** | Zero aliasów CLI, duplikatów specyfikacji i dowiązań symbolicznych (symlink). |
| **7** | **Blokada Awaryjna (Fail-Closed)** | Naruszenia granic pakietów, sekretów lub rozbieżności kontraktów zatrzymują wykonanie. |

---

## Kontrakty Integracji i Stopniowa Eskalacja (`--ci`, `--worktrees`)

- **Weryfikacja PR w CI i Integracje (`nomos verify --pr --json`, `--check-receipt`):** generuje potwierdzenia PR `SHA-256` (`~1 KB`), weryfikuje je offline w `~2ms` (`nomos verify --check-receipt <plik|-> --expect-commit <sha>`) lub z czystego pakietu Go stdlib ([`substrate/pkg/receipt`](substrate/pkg/receipt/receipt.go)), oraz generuje workflow GitHub Actions / GitLab CI (`nomos init --ci`, SARIF 2.1.0, `--mutate-diff`).
- **Równoległe izolowane `worktree` (`nomos init --worktrees`):** wymusza osobne katalogi `git worktree`, wykrywanie kolizji symboli (`MTPO`) oraz rozdział planów specyfikacji (`INT-*`) od kodu (`SUB-*`).
- **Pamięć projektu i wtyczka MCP (`nomos mem`, `nomos mcp`):** zapisuje zweryfikowane wzorce i pułapki w lokalnej bazie SQLite (`mneme.db`) i udostępnia je przez `nomos mcp`.
