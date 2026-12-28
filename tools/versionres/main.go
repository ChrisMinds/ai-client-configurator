// Command versionres generates rsrc_windows_amd64.syso with the app icon
// (resource group ID 3, expected by Wails) and Windows version metadata.
//
// Usage:
//
//	go run . -icon ../../build/windows/icon.ico -version V0.7 -out ../../rsrc_windows_amd64.syso
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func parseVersion(raw string) ([4]uint16, string, error) {
	display := strings.TrimSpace(raw)
	trimmed := strings.TrimPrefix(strings.TrimPrefix(display, "V"), "v")
	parts := strings.Split(trimmed, ".")
	if len(parts) == 0 || parts[0] == "" {
		return [4]uint16{}, "", fmt.Errorf("invalid version %q", raw)
	}
	var nums [4]uint16
	for i := 0; i < len(parts) && i < len(nums); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 || n > 65535 {
			return [4]uint16{}, "", fmt.Errorf("invalid version %q", raw)
		}
		nums[i] = uint16(n)
	}
	// Normalise to the V-prefixed form, e.g. V0.7 or V1.2.3.
	normalized := "V" + strings.Join(parts[:min(len(parts), 4)], ".")
	return nums, normalized, nil
}

func main() {
	iconPath := flag.String("icon", "build/windows/icon.ico", "ICO file to embed")
	versionRaw := flag.String("version", "V0.7", "version such as V0.7 or V1.0")
	outPath := flag.String("out", "rsrc_windows_amd64.syso", "output .syso file")
	flag.Parse()

	nums, display, err := parseVersion(*versionRaw)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	exeName := "AI-Client-Configurator-" + display + ".exe"

	iconFile, err := os.Open(*iconPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer iconFile.Close()
	ico, err := winres.LoadICO(iconFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	rs := winres.ResourceSet{}
	if err := rs.SetIcon(winres.RT_ICON, ico); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	vi := version.Info{FileVersion: nums, ProductVersion: nums}
	lang := uint16(0x409)
	numeric := strings.TrimPrefix(display, "V")
	for key, value := range map[string]string{
		version.ProductName:      "AI 客户端配置器",
		version.FileDescription:  "AI 客户端配置器",
		version.FileVersion:      numeric,
		version.ProductVersion:   display,
		version.InternalName:     "AI-Client-Configurator-" + display,
		version.OriginalFilename: exeName,
		version.Comments:         "OpenAI 兼容接口的一键客户端配置工具",
	} {
		if err := vi.Set(lang, key, value); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	rs.SetVersionInfo(vi)

	out, err := os.Create(*outPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer out.Close()
	if err := rs.WriteObject(out, winres.ArchAMD64); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (version %s, %s)\n", *outPath, display, exeName)
}
