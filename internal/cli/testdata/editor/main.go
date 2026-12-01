// This executable records inherited credentials and detects unexpected launches.
package main

import (
	"encoding/json"
	"os"
	"strconv"
)

func main() {
	data, err := json.Marshal(struct {
		UID, GID int
		Args     []string
	}{os.Geteuid(), os.Getegid(), os.Args[1:]})
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(os.Getenv("VIFSTAB_PROBE"), data, 0600); err != nil {
		panic(err)
	}
	if target := os.Args[len(os.Args)-1]; len(os.Args) > 1 {
		if replacement, ok := os.LookupEnv("VIFSTAB_EDITOR_WRITE"); ok {
			if err := os.WriteFile(target, []byte(replacement), 0600); err != nil {
				panic(err)
			}
		} else if suffix, ok := os.LookupEnv("VIFSTAB_EDITOR_APPEND"); ok && suffix != "" {
			f, err := os.OpenFile(target, os.O_WRONLY|os.O_APPEND, 0600)
			if err != nil {
				panic(err)
			}
			if _, err := f.WriteString(suffix); err != nil {
				_ = f.Close()
				panic(err)
			}
			if err := f.Close(); err != nil {
				panic(err)
			}
		}
	}
	code, _ := strconv.Atoi(os.Getenv("VIFSTAB_EDITOR_EXIT"))
	os.Exit(code)
}
