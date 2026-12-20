package main

import (
	"log"

	"github.com/egoist/mygo"
)

func main() {
	a := newApp()
	mygo.App.SetName("Coding Plan Usage")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.WhenReady(a.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
