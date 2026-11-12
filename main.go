package main

import (
	"log"

	"inviprog.uz/futsuga-office/internal/application"
)

func main() {
	if err := application.Run(); err != nil {
		log.Fatal(err)
	}
}
