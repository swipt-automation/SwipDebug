package main

import (
	"log"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: ci package [ipa] [tipa] [deb] | restamp_debs | metadata | altstore [-tag TAG]")
	}
	switch os.Args[1] {
	case "package":
		formats := os.Args[2:]
		if len(formats) == 0 {
			formats = []string{"ipa", "tipa", "deb"}
		}
		for _, format := range formats {
			if err := packageArtifact(format); err != nil {
				log.Fatal(err)
			}
		}
	case "restamp_debs":
		restampDebs()
	case "metadata":
		writeMetadata()
	case "altstore":
		buildAltStoreSource(os.Args[2:])
	default:
		log.Fatal("unknown command: ", os.Args[1])
	}
}
