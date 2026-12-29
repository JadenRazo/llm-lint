package gitrepo

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-billy/v5"
)

// countingFS holds one file, for every name, and counts how often it is read.
type countingFS struct {
	billy.Filesystem
	content []byte
	stat    bool
	reads   int
}

type countingFile struct {
	billy.File
	fs   *countingFS
	rest io.Reader
}

type countingFileWithStat struct{ *countingFile }

func (countingFileWithStat) Stat() (os.FileInfo, error) { return nil, os.ErrInvalid }

func (fs *countingFS) Open(string) (billy.File, error) {
	f := &countingFile{fs: fs, rest: bytes.NewReader(fs.content)}
	if fs.stat {
		return countingFileWithStat{f}, nil
	}
	return f, nil
}

func (f *countingFile) Read(b []byte) (int, error) {
	f.fs.reads++
	return f.rest.Read(b)
}

func TestOwnObjects_ReadsIndexesInLargePieces(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789abcdef"), 1000)
	index := filepath.Join("objects", "pack", "pack-1.idx")
	tests := []struct {
		name, file string
		stat       bool
		buffered   bool
	}{
		{name: "index", file: index, buffered: true},
		{name: "index with slashes", file: "objects/pack/pack-1.idx", buffered: true},
		{name: "index with a Stat", file: index, stat: true},
		{name: "pack", file: filepath.Join("objects", "pack", "pack-1.pack")},
		{name: "index elsewhere", file: filepath.Join("refs", "heads", "pack-1.idx")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := &countingFS{content: content, stat: tt.stat}
			f, err := ownObjects{fs}.Open(tt.file)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := f.(interface{ Stat() (os.FileInfo, error) }); ok != tt.stat {
				t.Errorf("file has a Stat: %v, want %v", ok, tt.stat)
			}
			var got []byte
			for piece := make([]byte, 4); ; {
				n, err := io.ReadFull(f, piece)
				got = append(got, piece[:n]...)
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Equal(got, content) {
				t.Errorf("read %d bytes that differ from the %d in the file", len(got), len(content))
			}
			if buffered := fs.reads < 10; buffered != tt.buffered {
				t.Errorf("%d reads of the file, want buffered: %v", fs.reads, tt.buffered)
			}
		})
	}
}
