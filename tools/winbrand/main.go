// Command winbrand generates or checks the Windows executable resources used
// by both plain go build (Desktop packaging) and mygo build (standalone).
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"strings"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

const executable = "pinable-remote.exe"

func main() {
	check := flag.Bool("check", false, "compare the tracked resources without writing")
	verify := flag.String("verify", "", "verify the resources in an actual Windows executable")
	flag.Parse()
	if err := run(*check, *verify); err != nil {
		log.Fatal(err)
	}
}

func run(check bool, verify string) error {
	var cfg struct{ Name, Identifier, Version, Publisher, Copyright string }
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	raw, err = os.ReadFile("resources/icon.png")
	if err != nil {
		return err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	icon, err := winres.NewIconFromResizedImage(img, []int{16, 24, 32, 48, 64, 128, 256})
	if err != nil {
		return err
	}

	const lang = 0x409
	vi := version.Info{}
	for key, value := range map[string]string{
		version.CompanyName: cfg.Publisher, version.LegalCopyright: cfg.Copyright,
		version.ProductName: cfg.Name, version.FileDescription: cfg.Name,
		version.InternalName: executable, version.OriginalFilename: executable,
		"MyGoIdentifier": cfg.Identifier,
	} {
		if err := vi.Set(lang, key, value); err != nil {
			return err
		}
	}
	vi.SetFileVersion(cfg.Version)
	vi.SetProductVersion(cfg.Version)
	var resources winres.ResourceSet
	if err := resources.SetIcon(winres.ID(1), icon); err != nil {
		return err
	}
	resources.SetVersionInfo(vi)
	var a, b, c, d uint16
	if n, _ := fmt.Sscanf(cfg.Version, "%d.%d.%d.%d", &a, &b, &c, &d); n < 3 {
		return fmt.Errorf("mygo.json has an invalid Windows version: %q", cfg.Version)
	}
	resources.SetManifest(winres.AppManifest{
		Identity:            winres.AssemblyIdentity{Name: cfg.Identifier, Version: [4]uint16{a, b, c, d}},
		Compatibility:       winres.Win10AndAbove,
		DPIAwareness:        winres.DPIPerMonitorV2,
		UseCommonControlsV6: true,
	})
	// Keep MyGo's UTF-8 manifest setting when supplying our own resource object.
	manifest := resources.Get(winres.RT_MANIFEST, winres.ID(1), winres.LCIDDefault)
	withCodePage := strings.Replace(string(manifest), "</windowsSettings>",
		"<activeCodePage xmlns=\"http://schemas.microsoft.com/SMI/2019/WindowsSettings\">UTF-8</activeCodePage></windowsSettings>", 1)
	if err := resources.Set(winres.RT_MANIFEST, winres.ID(1), winres.LCIDDefault, []byte(withCodePage)); err != nil {
		return err
	}

	if verify != "" {
		f, err := os.Open(verify)
		if err != nil {
			return err
		}
		defer f.Close()
		actual, err := winres.LoadFromEXE(f)
		if err != nil {
			return err
		}
		fail := false
		resources.Walk(func(typ, id winres.Identifier, locale uint16, data []byte) bool {
			if !bytes.Equal(data, actual.Get(typ, id, locale)) {
				fail = true
				fmt.Fprintf(os.Stderr, "resource mismatch: %v/%v/%d\n", typ, id, locale)
			}
			return true
		})
		if fail {
			return fmt.Errorf("unexpected executable resources: %s", verify)
		}
		fmt.Printf("%s: %s, original filename %s, 7 icon sizes verified\n", verify, cfg.Name, executable)
		return nil
	}
	for _, arch := range []winres.Arch{winres.ArchAMD64, winres.ArchARM64} {
		var out bytes.Buffer
		if err := resources.WriteObject(&out, arch); err != nil {
			return err
		}
		path := fmt.Sprintf("pinable_windows_%s.syso", arch)
		if check {
			prev, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !bytes.Equal(prev, out.Bytes()) {
				return fmt.Errorf("%s is stale; run go generate .", path)
			}
		} else if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return nil
}
