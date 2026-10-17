package main

import "testing"

func TestImportedAliasesCannotBypassConventions(t *testing.T) {
	for _, source := range []string{
		`package example; import e "os"; func f() { e.Getenv("TOKEN") }`,
		`package example; import e "os"; func f() { e.LookupEnv("TOKEN") }`,
		`package example; import "syscall"; func f() { syscall.Getenv("TOKEN") }`,
		`package example; import l "log/slog"; func f() { l.Info("message") }`,
		`package example; import "log"; func f() { log.Println("message") }`,
		`package example; import . "os"; func f() { Getenv("TOKEN") }`,
	} {
		found, err := checkSource("backend/example/main.go", []byte(source))
		if err != nil || len(found) == 0 {
			t.Fatal("prohibited configuration/logging accepted", err)
		}
	}
	allowed := `package example; import ("github.com/ilyakaznacheev/cleanenv"; "go.uber.org/zap"); func f() { var c struct{}; cleanenv.ReadEnv(&c); zap.L().Info("message") }`
	if found, err := checkSource("backend/example/main.go", []byte(allowed)); err != nil || len(found) != 0 {
		t.Fatal("cleanenv/zap rejected", found, err)
	}
}
