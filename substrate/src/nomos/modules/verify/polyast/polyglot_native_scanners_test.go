package polyast

import (
	"testing"
)

func TestPolyglotNativeScanners_JavaAndCSharpAnnotationsAndNullables(t *testing.T) {
	javaSrc := []byte("public class Service {\n\t/** Runs task */\n\t@Override\n\tpublic int run(int x) throws java.io.IOException {\n\t\treturn x + 1;\n\t}\n}\n")
	jMetrics, jErr := scanJava("Service.java", javaSrc)
	if jErr != nil || len(jMetrics) != 1 || !jMetrics[0].Documented || jMetrics[0].EmptyBlock {
		t.Fatalf("unexpected java metrics: err=%v metrics=%+v", jErr, jMetrics)
	}

	csSrc := []byte("public class Repo {\n\t/// Finds item\n\t[HttpGet]\n\tpublic async Task<Order?> FindAsync(string id) where T : class {\n\t\treturn await Load(id);\n\t}\n}\n")
	cMetrics, cErr := scanCSharp("Repo.cs", csSrc)
	if cErr != nil || len(cMetrics) != 1 || cMetrics[0].Name != "FindAsync" || !cMetrics[0].Documented {
		t.Fatalf("unexpected csharp metrics: err=%v metrics=%+v", cErr, cMetrics)
	}
}

func TestPolyglotNativeScanners_KotlinExprBodyAndCppHeaderDefs(t *testing.T) {
	ktSrc := []byte("class Buf {\n  override fun buffer() = this\n  override fun read(n: Int): Int {\n    return n + 1\n  }\n}\n")
	ktMetrics, ktErr := scanKotlin("Buffer.kt", ktSrc)
	if ktErr != nil || len(ktMetrics) != 2 || ktMetrics[0].Name != "buffer" || ktMetrics[0].LOC != 1 || ktMetrics[1].Name != "read" {
		t.Fatalf("expected kotlin single-line expr func buffer() LOC=1, got err=%v metrics=%+v", ktErr, ktMetrics)
	}

	hdrSrc := []byte("struct FormatBuf {\n  explicit FormatBuf(int x) : x_(x) {}\n  void on_year(int y) {}\n  int bad_header_stub() {}\n};\n")
	hMetrics, hErr := scanC("include/fmt/chrono.h", hdrSrc)
	if hErr != nil {
		t.Fatalf("scanC header err: %v", hErr)
	}
	emptyByName := map[string]bool{}
	for _, m := range hMetrics {
		emptyByName[m.Name] = m.EmptyBlock
	}
	if emptyByName["FormatBuf"] || emptyByName["on_year"] {
		t.Fatalf("expected C++ member-initializer ctor and header void hook not flagged empty, got %+v", hMetrics)
	}
	if !emptyByName["bad_header_stub"] {
		t.Fatalf("expected non-void empty header function flagged empty, got %+v", hMetrics)
	}

	cppSrc := []byte("int real_stub() {}\n")
	cppMetrics, cppErr := scanC("src/service.cpp", cppSrc)
	if cppErr != nil || len(cppMetrics) != 1 || !cppMetrics[0].EmptyBlock {
		t.Fatalf("expected real .cpp empty stub flagged, got err=%v metrics=%+v", cppErr, cppMetrics)
	}

	rbSrc := []byte("module M\n  def head(*args, &block) super(*route_args(args), &block) end\n  def empty_one() end\n  def todo_one() raise NotImplementedError end\nend\n")
	rbMetrics, rbErr := scanRuby("multi_route.rb", rbSrc)
	if rbErr != nil || len(rbMetrics) != 3 {
		t.Fatalf("scanRuby failed: err=%v metrics=%+v", rbErr, rbMetrics)
	}
	if rbMetrics[0].EmptyBlock || !rbMetrics[1].EmptyBlock || !rbMetrics[2].EmptyBlock {
		t.Fatalf("expected parenthesized 1-line Ruby body non-empty and empty/NotImplementedError stubs flagged, got %+v", rbMetrics)
	}
}
