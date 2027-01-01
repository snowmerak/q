// Package garu runs garu-ko 0.15.8's wasm-bindgen tokenizer without a JS runtime.
// A tokenizer belongs to one serial indexing/query client.
package garu

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"golang.org/x/text/unicode/norm"
)

// wasm-bindgen uses numeric object handles. Reserve one for the only
// array produced per call and allocate contiguous handles for its strings.
const arrayHandle = 200

type Tokenizer struct {
	runtime  wazero.Runtime
	mod      api.Module
	instance uint32
	words    []string
}

func load(dir, name, digest string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != digest {
		return nil, fmt.Errorf("unexpected %s: require garu-ko@0.15.8", name)
	}
	return b, nil
}

func New(ctx context.Context, dir string) (*Tokenizer, error) {
	wasm, err := load(dir, "pkg/garu_wasm_bg.wasm", "a1fb116a6add08bb726406986918c61163e28887e0f7834aaafcc58638448d90")
	if err != nil {
		return nil, err
	}
	model, err := load(dir, "models/base.gmdl", "41fc8a67adb1606a1093f8da5203bd22381b092273aaf5b3f6c7e7ec0b5391f3")
	if err != nil {
		return nil, err
	}
	t := &Tokenizer{runtime: wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(2048))}
	if err = t.init(ctx, wasm, model); err != nil {
		_ = t.Close()
		return nil, err
	}
	return t, nil
}
func (t *Tokenizer) Close() error { return t.runtime.Close(context.Background()) }

// Only the constructor and tokenize are used. The pinned module returns an
// array of strings. Other wasm-bindgen conversions must fail closed.
func (t *Tokenizer) init(ctx context.Context, wasm, model []byte) error {
	compiled, err := t.runtime.CompileModule(ctx, wasm)
	if err != nil {
		return err
	}
	builders := map[string]wazero.HostModuleBuilder{}
	start := time.Now()
	for _, def := range compiled.ImportedFunctions() {
		mod, name, _ := def.Import()
		if builders[mod] == nil {
			builders[mod] = t.runtime.NewHostModuleBuilder(mod)
		}
		host := api.GoModuleFunc(func(_ context.Context, m api.Module, s []uint64) {
			switch name {
			case "performance_now":
				s[0] = api.EncodeF64(float64(time.Since(start).Microseconds()) / 1000)
			case "__wbg_new_a70fbab9066b301f":
				s[0] = arrayHandle
			case "__wbindgen_cast_0000000000000002":
				b, ok := m.Memory().Read(uint32(s[0]), uint32(s[1]))
				if !ok {
					panic("invalid Garu string")
				}
				t.words = append(t.words, string(b))
				s[0] = uint64(len(t.words) + arrayHandle)
			case "__wbg_set_282384002438957f":
				if s[0] != arrayHandle || s[1]+arrayHandle+1 != s[2] {
					panic("unexpected Garu array layout")
				}
			case "__wbindgen_object_drop_ref", "__wbindgen_object_clone_ref":
			default:
				panic("unsupported Garu binding " + name)
			}
		})
		builders[mod].NewFunctionBuilder().WithGoModuleFunction(host, def.ParamTypes(), def.ResultTypes()).Export(name)
	}
	for _, b := range builders {
		if _, err = b.Instantiate(ctx); err != nil {
			return err
		}
	}
	t.mod, err = t.runtime.InstantiateModule(ctx, compiled, wazero.NewModuleConfig())
	if err != nil {
		return err
	}
	t.instance, err = t.run(ctx, "garuwasm_new", model)
	return err
}

func (t *Tokenizer) run(ctx context.Context, name string, data []byte) (uint32, error) {
	stack := t.mod.ExportedFunction("__wbindgen_add_to_stack_pointer")
	ret, err := stack.Call(ctx, api.EncodeI32(-16))
	if err != nil {
		return 0, err
	}
	defer func() { _, _ = stack.Call(ctx, 16) }()
	ptr, err := t.mod.ExportedFunction("__wbindgen_export").Call(ctx, uint64(len(data)), 1)
	if err != nil {
		return 0, err
	}
	mem := t.mod.Memory()
	if !mem.Write(uint32(ptr[0]), data) {
		return 0, fmt.Errorf("input outside Garu memory")
	}
	args := []uint64{ret[0], ptr[0], uint64(len(data)), 0}
	if name == "garuwasm_tokenize" {
		args = []uint64{ret[0], uint64(t.instance), ptr[0], uint64(len(data))}
	}
	if _, err = t.mod.ExportedFunction(name).Call(ctx, args...); err != nil {
		return 0, err
	}
	failed, ok := mem.ReadUint32Le(uint32(ret[0]) + 8)
	if !ok || failed != 0 {
		return 0, fmt.Errorf("%s failed", name)
	}
	v, ok := mem.ReadUint32Le(uint32(ret[0]))
	if !ok || v == 0 {
		return 0, fmt.Errorf("invalid %s return", name)
	}
	return v, nil
}

func (t *Tokenizer) Terms(ctx context.Context, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	t.words = nil
	v, err := t.run(ctx, "garuwasm_tokenize", []byte(norm.NFC.String(text)))
	if err != nil {
		return "", err
	}
	if v != arrayHandle {
		return "", fmt.Errorf("unexpected Garu result")
	}
	words := make([]string, 0, len(t.words))
	for _, w := range t.words {
		if strings.IndexFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			words = append(words, strings.ToLower(w))
		}
	}
	return strings.Join(words, " "), nil
}
