package polyast

import (
	"context"
	"testing"
)

func TestPolyglotBodyWalker_SemicolonFreeDefaultObjectParams(t *testing.T) {
	src := `async function listPrimitives(client) {
  const promises = []
  if (client.ready) {
    promises.push(client.listTools().then(({ tools }) => {
      return tools
    }))
  }
  await Promise.all(promises)
  return promises
}

async function connectServer(transport, options = {}) {
  const spinner = createSpinner('Connecting...')
  try {
    await transport.start()
  } catch (err) {
    spinner.stop()
    throw err
  }
  while (true) {
    const primitive = await nextPrimitive()
    if (primitive.type === 'resource') {
      await readResource(primitive.uri)
    } else if (primitive.type === 'resource-template') {
      if (primitive.expanded !== null) {
        await readResource(primitive.expanded)
      } else {
        logEmpty()
      }
    } else if (primitive.type === 'tool') {
      await callTool(primitive.name)
    } else if (primitive.type === 'prompt') {
      await getPrompt(primitive.name)
    }
    if (options.compact && primitive.done) {
      return primitive
    }
  }
}

async function readConfig(configFilePath, { silent = false } = {}) {
  if (!configFilePath) {
    throw new Error('missing')
  }
  if (silent) {
    return loadSilent(configFilePath)
  }
  return loadVerbose(configFilePath)
}

export async function runWithConfigNonInteractive(cfg) {
  try {
    console.log(JSON.stringify(cfg))
  } catch (err) {
    console.error(err.message)
    process.exit(1)
  }
}

export async function runWithConfig(configPath, options = {}) {
  const cfg = await readConfig(configPath)
  await connectServer(cfg, options)
}

export async function connectRemoteServer(uri, init, options = {}) {
  const createTransport = () => {
    return init(uri)
  }
  await connectServer(createTransport(), options)
}

export async function runWithURL(uri, options = {}) {
  await connectRemoteServer(uri, (auth) => buildTransport(uri, { auth }), options)
}
`
	funcs, err := ExtractFunctions("javascript", "src/mcp.js", []byte(src))
	if err != nil {
		t.Fatalf("ExtractFunctions failed: %v", err)
	}
	byName := indexFuncsByName(funcs)
	for _, fn := range funcs {
		if fn.EmptyBlock {
			t.Errorf("unexpected false-positive EmptyBlock on %s (line %d, loc %d)", fn.Name, fn.Line, fn.LOC)
		}
	}
	assertConnectServerMetrics(t, byName["connectServer"])
	for _, want := range []string{"listPrimitives", "readConfig", "runWithConfig", "connectRemoteServer", "runWithURL"} {
		if _, ok := byName[want]; !ok {
			t.Errorf("missing expected function %q in extracted metrics", want)
		}
	}
}

func assertConnectServerMetrics(t *testing.T, fn FunctionMetric) {
	t.Helper()
	if fn.Name != "connectServer" {
		t.Fatalf("connectServer not extracted")
	}
	if fn.Complexity < 9 || fn.Cognitive < 12 || fn.MaxNesting < 3 || fn.LOC < 25 {
		t.Errorf("connectServer body truncated: got CC=%d Cog=%d Nest=%d LOC=%d", fn.Complexity, fn.Cognitive, fn.MaxNesting, fn.LOC)
	}
}

func indexFuncsByName(funcs []FunctionMetric) map[string]FunctionMetric {
	out := make(map[string]FunctionMetric, len(funcs))
	for _, fn := range funcs {
		out[fn.Name] = fn
	}
	return out
}

func TestPolyglotBodyWalker_GenuineStubsWithDefaultParamsAndNestedTemplates(t *testing.T) {
	ctx := context.Background()
	eng, err := GetDefaultEngine()
	if err != nil {
		t.Fatalf("GetDefaultEngine: %v", err)
	}

	stubSrc := `export async function stubEmpty(uri: string, options = {}): Promise<void> {}

export function stubReturnType(x: { a: number } = { a: 1 }): { ok: boolean } {
  throw new Error('not implemented')
}

export function legitReturnType(x: { a: number } = { a: 1 }): { ok: boolean } {
  return { ok: x.a > 0 }
}
`
	rep, pErr := eng.ParseAndEvaluate(ctx, "stubs.ts", []byte(stubSrc))
	if pErr != nil {
		t.Fatalf("ParseAndEvaluate stubs.ts: %v", pErr)
	}
	if len(rep.EmptyBlocks) != 2 {
		t.Fatalf("expected exactly 2 genuine stubs (stubEmpty, stubReturnType), got %v", rep.EmptyBlocks)
	}

	tplSrc := "export function renderNested(name: string, items: string[]): string {\n" +
		"  const msg = `outer ${items.map((x) => `inner ${x} ${name}`).join(',')}`\n" +
		"  if (items.length > 0) {\n" +
		"    return msg\n" +
		"  }\n" +
		"  return ''\n" +
		"}\n"
	tplRep, tplErr := eng.ParseAndEvaluate(ctx, "tpl.ts", []byte(tplSrc))
	if tplErr != nil {
		t.Fatalf("ParseAndEvaluate nested template literal failed: %v", tplErr)
	}
	if len(tplRep.Functions) != 1 || tplRep.Functions[0].Complexity != 2 || len(tplRep.EmptyBlocks) != 0 {
		t.Fatalf("unexpected nested template evaluation: %+v", tplRep)
	}
}
