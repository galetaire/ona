// Command syso writes rsrc_windows_<arch>.syso beside Ona's main package,
// which go build links into Ona.exe: its icon (Ona's wave, as resource 3,
// where Wails and Windows look for it), its manifest and its version, read
// from version.go. Run it from apps/ona-desktop: go run ./build/syso
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"regexp"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func main() {
	arch := flag.String("arch", "amd64", "amd64 or arm64")
	ico := flag.String("ico", "", "also write the icon as an .ico file here (for the installer)")
	flag.Parse()
	log.SetFlags(0)

	src, err := os.ReadFile("version.go")
	if err != nil {
		log.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^var version = "([0-9]+\.[0-9]+\.[0-9]+)"$`).FindSubmatch(src)
	if m == nil {
		log.Fatal("version.go: no version")
	}
	ver := string(m[1])

	data, err := os.ReadFile("icons/icon256.png")
	if err != nil {
		log.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		log.Fatal(err)
	}
	// 256, 64, 48, 32 and 16 pixels
	icon, err := winres.NewIconFromResizedImage(img, nil)
	if err != nil {
		log.Fatal(err)
	}

	if *ico != "" {
		f, err := os.Create(*ico)
		if err != nil {
			log.Fatal(err)
		}
		if err := icon.SaveICO(f); err != nil {
			log.Fatal(err)
		}
		if err := f.Close(); err != nil {
			log.Fatal(err)
		}
	}

	var rs winres.ResourceSet
	if err := rs.SetIcon(winres.ID(3), icon); err != nil {
		log.Fatal(err)
	}
	rs.SetManifest(winres.AppManifest{
		Description:         "Ona: private mail between Handshake names",
		Compatibility:       winres.Win10AndAbove,
		ExecutionLevel:      winres.AsInvoker,
		DPIAwareness:        winres.DPIPerMonitorV2,
		LongPathAware:       true,
		UseCommonControlsV6: true,
	})
	var vi version.Info
	vi.SetFileVersion(ver)
	vi.SetProductVersion(ver)
	for k, v := range map[string]string{
		version.ProductName:      "Ona",
		version.FileDescription:  "Ona",
		version.CompanyName:      "galetaire",
		version.Comments:         "Private mail between Handshake names, over Nostr",
		version.LegalCopyright:   "Copyright (c) 2026 galetaire, MIT License",
		version.InternalName:     "Ona",
		version.OriginalFilename: "Ona.exe",
	} {
		if err := vi.Set(version.LangDefault, k, v); err != nil {
			log.Fatal(err)
		}
	}
	rs.SetVersionInfo(vi)

	out := fmt.Sprintf("rsrc_windows_%s.syso", *arch)
	f, err := os.Create(out)
	if err != nil {
		log.Fatal(err)
	}
	if err := rs.WriteObject(f, winres.Arch(*arch)); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
	log.Printf("%s: Ona %s", out, ver)
}
