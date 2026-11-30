package contracts

import (
	"embed"
	"encoding/json"
)

//go:embed *.json
var Files embed.FS

type Route struct{ Method, Path, Access string }

func Routes() []Route {
	b, err := Files.ReadFile("routes.json")
	if err != nil {
		panic(err)
	}
	var routes []Route
	if err = json.Unmarshal(b, &routes); err != nil {
		panic(err)
	}
	return routes
}
