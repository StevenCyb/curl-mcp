package main

import (
	"log"
	"os"
)

func main() {
	log.SetOutput(os.Stderr)
	log.SetPrefix("[curl-mcp] ")

	s := newServer()
	if err := s.run(); err != nil {
		log.Fatal(err)
	}
}
