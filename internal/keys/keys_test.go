package keys

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want Action
	}{
		{"nothing", []byte("abc"), None},
		{"escape", []byte{keyESC}, Cancel},
		{"ctrl-b", []byte{keyCtrB}, Background},
		{"ctrl-b among others", []byte{'x', keyCtrB, 'y'}, Background},
		{"escape wins over ctrl-b", []byte{keyCtrB, keyESC}, Cancel},
		{"empty", nil, None},
	}
	for _, tc := range cases {
		if got := classify(tc.in); got != tc.want {
			t.Errorf("%s: classify = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestActionString(t *testing.T) {
	if None.String() != "None" || Cancel.String() != "Cancel" || Background.String() != "Background" {
		t.Error("unexpected action labels")
	}
}

// Without a terminal, Begin is a no-op and Check must never report a key.
func TestCheckIsInertWithoutTerminal(t *testing.T) {
	restore := Begin()
	defer restore()

	if got := Check(); got != None {
		t.Errorf("Check = %v, want None", got)
	}
}
