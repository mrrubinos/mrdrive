package engine

import "testing"

func TestSpace(t *testing.T) {
	p := openPair(t, nil)
	for name, read := range map[string]func() (Usage, error){
		"local":  func() (Usage, error) { return p.folder.LocalSpace(t.Context()) },
		"remote": func() (Usage, error) { return p.folder.RemoteSpace(t.Context()) },
	} {
		u, err := read()
		if err != nil {
			t.Fatalf("%s space: %v", name, err)
		}
		if u.Total <= 0 || u.Free <= 0 || u.Used <= 0 || u.Free > u.Total {
			t.Errorf("%s space = %+v, want positive used, free and total", name, u)
		}
	}
}
