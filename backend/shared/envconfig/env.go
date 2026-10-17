package envconfig

import (
	"fmt"
	"regexp"

	"github.com/ilyakaznacheev/cleanenv"
)

var environmentName = regexp.MustCompile(`\benv ([A-Z][A-Z0-9_]*)`)

// Read parses typed environment fields without exposing their values in errors.
func Read(destination any) error {
	if err := cleanenv.ReadEnv(destination); err != nil {
		if name := environmentName.FindStringSubmatch(err.Error()); len(name) == 2 {
			return fmt.Errorf("invalid %s configuration", name[1])
		}
		return fmt.Errorf("invalid environment configuration for %T", destination)
	}
	return nil
}
