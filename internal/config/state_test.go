package config

import "testing"

func TestUserStateDirFallback(t *testing.T) {
	for _, tc := range []struct{xdg, home, want string; fail bool}{
		{"/custom/state","/home/example","/custom/state/vifstab",false},
		{"","/home/example","/home/example/.local/state/vifstab",false},
		{"relative","/home/example","/home/example/.local/state/vifstab",false},
		{"/bad\x00path","/home/example","/home/example/.local/state/vifstab",false},
		{"","", "",true},
		{"relative","relative","",true},
		{"/custom/state","","/custom/state/vifstab",false},
	}{
		got,err:=UserStateDir(tc.xdg,tc.home)
		if (err!=nil)!=tc.fail||got!=tc.want{t.Errorf("state(%q,%q)=%q,%v want %q",tc.xdg,tc.home,got,err,tc.want)}
	}
}
