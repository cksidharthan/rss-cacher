package main

import (
	"log"

	"github.com/cksidharthan/rss-cacher/cmd"
)

func main() {
	err := cmd.Start()
	if err != nil {
		log.Fatalf("error running application :%v", err)
	}
}
