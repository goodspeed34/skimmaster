// Build on the target OS. Only adapters require a native compiler.
package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"skimmaster/internal/bundle"
	"sort"
	"strings"
)

const receiver = "2431b123c1053c0850bb7e407d3a8145aa100130"
const fftHash = "5630c24cdeb33b131612f7eb4b1a9934234754f9f388ff8617458d0be6f239a1"

func must(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func run(dir, name string, args ...string) {
	c := exec.Command(name, args...)
	c.Dir = dir
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	must(c.Run())
}
func output(name string, args ...string) string {
	b, e := exec.Command(name, args...).Output()
	must(e)
	return strings.TrimSpace(string(b))
}
func save(path string, b []byte, mode os.FileMode) {
	must(os.MkdirAll(filepath.Dir(path), 0755))
	must(os.WriteFile(path, b, mode))
	must(os.Chmod(path, mode))
}
func copyFile(dst, src string, mode os.FileMode) {
	b, e := os.ReadFile(src)
	must(e)
	save(dst, b, mode)
}
func archive(path string, entries map[string]string) {
	f, e := os.Create(path)
	must(e)
	z := zip.NewWriter(f)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		path := entries[name]
		in, e := os.Open(path)
		must(e)
		st, e := in.Stat()
		must(e)
		h, e := zip.FileInfoHeader(st)
		must(e)
		h.Name = filepath.ToSlash(name)
		h.Method = zip.Deflate
		w, e := z.CreateHeader(h)
		must(e)
		_, e = io.Copy(w, in)
		must(e)
		must(in.Close())
	}
	must(z.Close())
	must(f.Close())
}
func main() {
	target := runtime.GOOS + "-" + runtime.GOARCH
	root := "dist/" + target
	if os.Getenv("SKIM_RELEASE_STAGE") == "1" {
		root = "build8/stage/" + target
	}
	build := "build8/" + target
	must(os.MkdirAll("build8", 0755))
	if _, e := os.Stat(build + "/build.ninja"); os.IsNotExist(e) {
		run(".", "meson", "setup", build, "decoders")
	}
	run(".", "meson", "compile", "-C", build)
	run(".", "meson", "test", "-C", build, "--print-errorlogs")
	files := map[string]string{}
	add := func(name, src string, mode os.FileMode) {
		p := root + "/" + name
		copyFile(p, src, mode)
		files[name] = p
	}
	if runtime.GOOS == "windows" && len(os.Args) > 1 {
		must(os.MkdirAll(root+"/extio", 0755))
		const host = "extio/easyspyserv-extio64.exe"
		if runtime.GOARCH == "amd64" {
			run(".", "clang", "-std=c11", "-O2", "-municode", "-static", "-o", root+"/"+host, "decoders/extio/host.c")
			files[host] = root + "/" + host
			run(".", "cmd.exe", "/d", "/c", "scripts\\build-extio32.cmd")
			add("extio/easyspyserv-extio32.exe", "build8/host32.exe", 0755)
		}
	}
	manifest := map[string]bundle.Item{}
	for _, m := range []string{"CW", "FT8", "FT4", "WSPR"} {
		n := bundle.Binary(bundle.Name(m))
		src := build + "/" + n
		i := bundle.Item{Path: src}
		must(bundle.Probe(&i, m))
		sum, e := bundle.Digest(src)
		must(e)
		i.Path = n
		i.SHA256 = sum
		manifest[n] = i
		add("decoders/"+n, src, 0755)
	}
	raw, e := json.MarshalIndent(manifest, "", "  ")
	must(e)
	const index = "decoders/decoders.json"
	files[index] = root + "/" + index
	save(files[index], raw, 0644)
	if len(os.Args) == 1 {
		return
	}
	if os.Args[1] != "package" {
		log.Fatal("expected package")
	}
	if output("git", "-C", "../easyspyserv", "rev-parse", "HEAD") != receiver || output("git", "-C", "../easyspyserv", "status", "--porcelain") != "" {
		log.Fatal("require clean EasySpyServ " + receiver)
	}
	if output("pkg-config", "--modversion", "fftw3f") != "3.3.11" {
		log.Fatal("release requires FFTW 3.3.11")
	}
	fft := "build8/fftw.tar.gz"
	if _, e := os.Stat(fft); os.IsNotExist(e) {
		run(".", "curl", "-fSL", "https://www.fftw.org/fftw-3.3.11.tar.gz", "-o", fft)
	}
	sum, e := bundle.Digest(fft)
	must(e)
	if sum != fftHash {
		log.Fatal("wrong FFTW source digest")
	}
	must(os.Setenv("CGO_ENABLED", "0"))
	for name, dir := range map[string]string{"skimmasterd": ".", "easyspyserv": "../easyspyserv"} {
		n := bundle.Binary(name)
		p, e := filepath.Abs(root + "/" + n)
		must(e)
		run(dir, "go", "build", "-buildvcs=false", "-trimpath", "-o", p, "./cmd/"+name)
		files[n] = p
	}
	run(".", files[bundle.Binary("skimmasterd")], "--verify-decoders")
	for n, p := range map[string]string{"skimmaster": "LICENSE", "easyspyserv": "../easyspyserv/LICENSE", "wsprd": "decoders/third_party/wsprd/COPYING", "libmorsedec": "decoders/third_party/libmorsedec/COPYING", "simde": "decoders/third_party/libmorsedec/third_party/simde/COPYING", "ft8_lib": "decoders/third_party/ft8_lib/LICENSE", "kissfft": "decoders/third_party/ft8_lib/fft/COPYING", "fftw": "decoders/third_party/COPYING.fftw", "winpthreads": "decoders/third_party/COPYING.winpthreads"} {
		add("LICENSES/LICENSE-"+n+".txt", p, 0644)
	}
	for _, p := range []string{"README.md", "decoders/README.md", "configs/15m-native.example.json"} {
		add(p, p, 0644)
	}
	sources := map[string]string{"fftw-3.3.11.tar.gz": fft}
	for _, p := range strings.Split(output("git", "ls-files", "--cached", "--others", "--exclude-standard", "--", "go.mod", "cmd", "internal", "scripts", "decoders", "testdata", "configs/*.example.json", "README.md", "LICENSE"), "\n") {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); os.IsNotExist(err) {
			continue
		}
		if filepath.Base(p) != "LICENSE" && !strings.HasPrefix(filepath.Base(p), "COPYING") {
			switch filepath.Ext(p) {
			case ".cmd", ".go", ".mod", ".h", ".c", ".build", ".sh", ".ps1", ".md", ".svg", ".css", ".html", ".js", ".s", ".syso", ".ico":
			default:
				if p != "testdata/signals/tones.txt" && !strings.HasSuffix(p, ".example.json") {
					continue
				}
			}
		}
		info, err := os.Lstat(p)
		must(err)
		if !info.Mode().IsRegular() {
			log.Fatal("unexpected source entry ", p)
		}
		sources["skimmaster/"+p] = p
	}
	for _, p := range strings.Split(output("git", "-C", "../easyspyserv", "ls-files"), "\n") {
		sources["easyspyserv/"+p] = "../easyspyserv/" + p
	}
	files["source.zip"] = root + "/source.zip"
	archive(files["source.zip"], sources)
	dist := map[string]string{}
	for n, p := range files {
		dist["skimmaster-"+target+"/"+n] = p
	}
	path := "dist/skimmaster-" + target + ".zip"
	archive(path, dist)
	sum, e = bundle.Digest(path)
	must(e)
	save(path+".sha256", []byte(fmt.Sprintf("%s  %s\n", sum, filepath.Base(path))), 0644)
	fmt.Println(path, sum)
}
