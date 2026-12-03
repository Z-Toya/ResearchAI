package main

import (
	"flag"
	"log"
	"researchai/internal/config"
	"researchai/internal/model"
)

func main() {
	seed := flag.Bool("seed", false, "load demo fixtures")
	check := flag.Bool("check", false, "verify schema")
	flag.Parse()
	c, e := config.Load()
	if e != nil {
		log.Fatal(e)
	}
	db, e := model.Open(c.Database.Driver, c.Database.SQLite, c.Database.DSN)
	if e != nil {
		log.Fatal(e)
	}
	if *check {
		if !model.Ready(db) {
			log.Fatal("schema pending")
		}
		return
	}
	if e = model.Migrate(db); e != nil {
		log.Fatal(e)
	}
	if *seed || c.Seed {
		if e = model.Seed(db, c.Profile); e != nil {
			log.Fatal(e)
		}
	}
	log.Printf("schema v%d ready", model.Version)
}
