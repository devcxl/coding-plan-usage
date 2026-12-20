package main

import (
	"log"
	"os"
	"runtime"

	"github.com/egoist/mygo"
)

func main() {
	// MyGo 1.0 beta's Linux Vulkan swapchain can spin after repeated window
	// resizes (VK_ERROR_OUT_OF_DATE_KHR). The UI is lightweight, so default
	// to the CPU renderer on Linux; MYGO_GPU=1 still opts back in.
	if runtime.GOOS == "linux" && os.Getenv("MYGO_GPU") == "" {
		_ = os.Setenv("MYGO_GPU", "0")
	}
	a := newApp()
	a.enablePersistence(systemUIStatePath())
	a.accountsPath = systemManagedAccountsPath()
	mygo.App.SetName("Coding Plan Usage")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.WhenReady(a.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
