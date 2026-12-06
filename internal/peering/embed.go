package peering

import "embed"

//go:embed templates/eos/*.jet
var eosTemplates embed.FS

func readEOSTemplate(name string) (string, error) {
	b, err := eosTemplates.ReadFile("templates/eos/" + name)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
