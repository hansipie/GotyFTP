package sftptransfer

import "testing"

func TestResolvePath(t *testing.T) {
	cases := []struct {
		dir, path, want string
	}{
		{"/home/user", "file.txt", "/home/user/file.txt"},
		{"/home/user/", "file.txt", "/home/user/file.txt"},
		{"/home/user", "/etc/passwd", "/etc/passwd"},
		{"/", "file.txt", "/file.txt"},
		{"/home/user", "sub/file.txt", "/home/user/sub/file.txt"},
	}
	for _, tc := range cases {
		if got := ResolvePath(tc.dir, tc.path); got != tc.want {
			t.Errorf("ResolvePath(%q, %q) = %q, want %q", tc.dir, tc.path, got, tc.want)
		}
	}
}
