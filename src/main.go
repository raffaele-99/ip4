package main

import (
	"bufio"
	"fmt"
	"hash/fnv"
	"log"
	"net"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// ANSI color codes
var colors = []int{31, 32, 33, 34, 35, 36, 91, 92, 93, 94, 95, 96}

func getColorForInterface(name string) int {
	h := fnv.New32a()
	h.Write([]byte(name))
	return colors[h.Sum32()%uint32(len(colors))]
}

func colorize(text string, color int) string {
	return fmt.Sprintf("\033[1;%dm%s\033[0m", color, text)
}

// Get the default gateway/router for an interface
func getRouterForInterface(interfaceName string) string {
	switch runtime.GOOS {
	case "linux":
		return getRouterLinux(interfaceName)
	case "darwin":
		return getRouterMacOS(interfaceName)
	default:
		return ""
	}
}

func getRouterLinux(interfaceName string) string {
	// Try ip route first
	cmd := exec.Command("ip", "route", "show", "dev", interfaceName)
	output, err := cmd.Output()
	if err == nil {
		scanner := bufio.NewScanner(strings.NewReader(string(output)))
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "default via ") {
				fields := strings.Fields(line)
				if len(fields) >= 3 {
					return fields[2]
				}
			}
		}
	}

	// Fallback to route -n
	cmd = exec.Command("route", "-n")
	output, err = cmd.Output()
	if err != nil {
		return ""
	}

	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		line := scanner.Text()
		fields := strings.Fields(line)
		if len(fields) >= 8 && fields[0] == "0.0.0.0" && fields[7] == interfaceName {
			return fields[1]
		}
	}

	return ""
}

func getRouterMacOS(interfaceName string) string {
	cmd := exec.Command("netstat", "-rn")
	output, err := cmd.Output()
	if err != nil {
		return ""
	}

	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		line := scanner.Text()
		fields := strings.Fields(line)
		if len(fields) >= 6 && fields[0] == "default" && fields[5] == interfaceName {
			return fields[1]
		}
	}

	// Try with route get
	cmd = exec.Command("route", "get", "default")
	output, err = cmd.Output()
	if err != nil {
		return ""
	}

	var gateway, iface string
	scanner = bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "gateway:") {
			gateway = strings.TrimSpace(strings.TrimPrefix(line, "gateway:"))
		}
		if strings.HasPrefix(line, "interface:") {
			iface = strings.TrimSpace(strings.TrimPrefix(line, "interface:"))
		}
	}

	if iface == interfaceName && gateway != "" {
		return gateway
	}

	return ""
}

// Interface holds all details for a network interface.
type Interface struct {
	Name   string
	IPv4   string
	IPv6    []string
	MAC    string
	Router string
	Status string
}

func getInterface(iface net.Interface) Interface {
	info := Interface{Name: iface.Name}

	addrs, err := iface.Addrs()
	if err != nil {
		info.Status = "unknown"
		return info
	}

	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok {
			if ipNet.IP.To4() != nil {
				if info.IPv4 == "" {
					info.IPv4 = ipNet.IP.String()
				}
			} else if ipNet.IP.To16() != nil {
				if !ipNet.IP.IsLinkLocalUnicast() {
					info.IPv6 = append(info.IPv6, ipNet.IP.String())
				}
			}
		}
	}

	info.MAC = iface.HardwareAddr.String()
	if info.MAC == "" {
		info.MAC = "none"
	}

	info.Status = "down"
	if iface.Flags&net.FlagUp != 0 {
		if iface.Flags&net.FlagRunning != 0 {
			info.Status = "up"
		} else {
			info.Status = "up (no carrier)"
		}
	}

	info.Router = getRouterForInterface(iface.Name)
	if info.Router == "" {
		info.Router = "none"
	}

	return info
}

// Field returns the value for a field name, resolving common aliases.
// Returns the value and true if matched, or empty string and false if not.
func (i Interface) Field(name string) (string, bool) {
	switch strings.ToLower(name) {
	case "ip", "ip4", "ipv4", "4":
		if i.IPv4 == "" {
			return "none", true
		}
		return i.IPv4, true
	case "ip6", "ipv6", "6":
		if len(i.IPv6) == 0 {
			return "none", true
		}
		return strings.Join(i.IPv6, ", "), true
	case "mac", "m":
		return i.MAC, true
	case "router", "r":
		return i.Router, true
	case "status", "stat", "s":
		return i.Status, true
	default:
		return "", false
	}
}

func (i Interface) Print() {
	color := getColorForInterface(i.Name)
	fmt.Printf("%s\n", colorize(i.Name, color))

	ipv4 := i.IPv4
	if ipv4 == "" {
		ipv4 = "none"
	}
	fmt.Printf("  IPv4:   %s\n", ipv4)

	ipv6 := "none"
	if len(i.IPv6) > 0 {
		ipv6 = strings.Join(i.IPv6, ", ")
	}
	fmt.Printf("  IPv6:   %s\n", ipv6)

	fmt.Printf("  MAC:    %s\n", i.MAC)
	fmt.Printf("  Router: %s\n", i.Router)
	fmt.Printf("  Status: %s\n", i.Status)
}

func findInterface(name string) (*Interface, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("error getting network interfaces: %w", err)
	}
	for _, iface := range interfaces {
		if iface.Name == name {
			info := getInterface(iface)
			return &info, nil
		}
	}
	return nil, fmt.Errorf("interface '%s' not found", name)
}

// parseIPv4Part parses a single numeric part, handling decimal, octal (0-prefix), and hex (0x-prefix).
func parseIPv4Part(s string) (uint64, error) {
	if s == "" {
		return 0, fmt.Errorf("empty part")
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		return strconv.ParseUint(s[2:], 16, 64)
	}
	if len(s) > 1 && s[0] == '0' {
		return strconv.ParseUint(s, 8, 64)
	}
	return strconv.ParseUint(s, 10, 64)
}

// parseIPv4 parses an IPv4 address in any supported format and returns the 32-bit value.
// Supports: quad-dotted, 3/2/1-part shorthand, octal parts, hex parts, uint32 decimal/hex.
func parseIPv4(input string) (uint32, error) {
	parts := strings.Split(input, ".")

	switch len(parts) {
	case 1:
		v, err := parseIPv4Part(parts[0])
		if err != nil {
			return 0, fmt.Errorf("invalid address: %s", input)
		}
		if v > 0xFFFFFFFF {
			return 0, fmt.Errorf("value out of range: %s", input)
		}
		return uint32(v), nil
	case 2:
		a, err := parseIPv4Part(parts[0])
		if err != nil || a > 255 {
			return 0, fmt.Errorf("invalid address: %s", input)
		}
		b, err := parseIPv4Part(parts[1])
		if err != nil || b > 0xFFFFFF {
			return 0, fmt.Errorf("invalid address: %s", input)
		}
		return uint32(a)<<24 | uint32(b), nil
	case 3:
		a, err := parseIPv4Part(parts[0])
		if err != nil || a > 255 {
			return 0, fmt.Errorf("invalid address: %s", input)
		}
		b, err := parseIPv4Part(parts[1])
		if err != nil || b > 255 {
			return 0, fmt.Errorf("invalid address: %s", input)
		}
		c, err := parseIPv4Part(parts[2])
		if err != nil || c > 0xFFFF {
			return 0, fmt.Errorf("invalid address: %s", input)
		}
		return uint32(a)<<24 | uint32(b)<<16 | uint32(c), nil
	case 4:
		var result uint32
		for i, p := range parts {
			v, err := parseIPv4Part(p)
			if err != nil || v > 255 {
				return 0, fmt.Errorf("invalid address: %s", input)
			}
			result |= uint32(v) << uint(24-8*i)
		}
		return result, nil
	default:
		return 0, fmt.Errorf("invalid address: %s", input)
	}
}

func uint32ToDotted(v uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d", (v>>24)&0xff, (v>>16)&0xff, (v>>8)&0xff, v&0xff)
}

func uint32ToOctalDotted(v uint32) string {
	return fmt.Sprintf("%#o.%#o.%#o.%#o", (v>>24)&0xff, (v>>16)&0xff, (v>>8)&0xff, v&0xff)
}

func uint32ToHexDotted(v uint32) string {
	return fmt.Sprintf("%#x.%#x.%#x.%#x", (v>>24)&0xff, (v>>16)&0xff, (v>>8)&0xff, v&0xff)
}

func uint32To2Part(v uint32) string {
	return fmt.Sprintf("%d.%d", (v>>24)&0xff, v&0xffffff)
}

func uint32ToOctal2Part(v uint32) string {
	return fmt.Sprintf("%#o.%#o", (v>>24)&0xff, v&0xffffff)
}

func uint32ToHex2Part(v uint32) string {
	return fmt.Sprintf("%#x.%#x", (v>>24)&0xff, v&0xffffff)
}

func uint32To3Part(v uint32) string {
	return fmt.Sprintf("%d.%d.%d", (v>>24)&0xff, (v>>16)&0xff, v&0xffff)
}

func uint32ToOctal3Part(v uint32) string {
	return fmt.Sprintf("%#o.%#o.%#o", (v>>24)&0xff, (v>>16)&0xff, v&0xffff)
}

func uint32ToHex3Part(v uint32) string {
	return fmt.Sprintf("%#x.%#x.%#x", (v>>24)&0xff, (v>>16)&0xff, v&0xffff)
}

func cmdConvert(args []string) {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintf(os.Stderr, "Usage: ip4 convert <address> [format] [--no-label]\n\n")
		fmt.Fprintf(os.Stderr, "Converts an IPv4 address between formats.\n")
		fmt.Fprintf(os.Stderr, "The address can be an interface name, dotted notation,\n")
		fmt.Fprintf(os.Stderr, "uint32 decimal/hex, or shorthand with octal/hex parts.\n\n")
		fmt.Fprintf(os.Stderr, "Options:\n")
		fmt.Fprintf(os.Stderr, "  --no-label   Print values only, without labels\n\n")
		fmt.Fprintf(os.Stderr, "Formats:\n")
		fmt.Fprintf(os.Stderr, "  (default)    Show all formats\n")
		fmt.Fprintf(os.Stderr, "  dotted       Quad-dotted decimal (e.g. 127.0.0.1)\n")
		fmt.Fprintf(os.Stderr, "  decimal      32-bit unsigned integer (e.g. 2130706433)\n")
		fmt.Fprintf(os.Stderr, "  hex          32-bit hex (e.g. 0x7f000001)\n")
		fmt.Fprintf(os.Stderr, "  octal        Octal quad-dotted (e.g. 0177.0.0.01)\n")
		fmt.Fprintf(os.Stderr, "  hex-dotted   Hex quad-dotted (e.g. 0x7f.0x0.0x0.0x1)\n")
		fmt.Fprintf(os.Stderr, "  2-part       2-part shorthand (e.g. 127.1)\n")
		fmt.Fprintf(os.Stderr, "  octal-2-part Octal 2-part shorthand (e.g. 0177.01)\n")
		fmt.Fprintf(os.Stderr, "  hex-2-part   Hex 2-part shorthand (e.g. 0x7f.0x1)\n")
		fmt.Fprintf(os.Stderr, "  3-part       3-part shorthand (e.g. 127.0.1)\n")
		fmt.Fprintf(os.Stderr, "  octal-3-part Octal 3-part shorthand (e.g. 0177.0.01)\n")
		fmt.Fprintf(os.Stderr, "  hex-3-part   Hex 3-part shorthand (e.g. 0x7f.0x0.0x1)\n")
		return
	}

	input := args[0]

	// Try parsing as IP address first, then fall back to interface name
	value, err := parseIPv4(input)
	if err != nil {
		info, ifErr := findInterface(input)
		if ifErr != nil || info.IPv4 == "" {
			fmt.Fprintf(os.Stderr, "Error: %s\n", err)
			os.Exit(1)
		}
		value, err = parseIPv4(info.IPv4)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %s\n", err)
			os.Exit(1)
		}
	}

	format := ""
	noLabel := false
	for _, arg := range args[1:] {
		switch arg {
		case "--no-label":
			noLabel = true
		default:
			format = strings.ToLower(arg)
		}
	}

	switch format {
	case "":
		if noLabel {
			fmt.Println(uint32ToDotted(value))
			fmt.Printf("%d\n", value)
			fmt.Printf("0x%08x\n", value)
			fmt.Println(uint32ToOctalDotted(value))
			fmt.Println(uint32ToHexDotted(value))
			fmt.Println(uint32To2Part(value))
			fmt.Println(uint32ToOctal2Part(value))
			fmt.Println(uint32ToHex2Part(value))
			fmt.Println(uint32To3Part(value))
			fmt.Println(uint32ToOctal3Part(value))
			fmt.Println(uint32ToHex3Part(value))
		} else {
			fmt.Printf("dotted:       %s\n", uint32ToDotted(value))
			fmt.Printf("decimal:      %d\n", value)
			fmt.Printf("hex:          0x%08x\n", value)
			fmt.Printf("octal:        %s\n", uint32ToOctalDotted(value))
			fmt.Printf("hex-dotted:   %s\n", uint32ToHexDotted(value))
			fmt.Printf("2-part:       %s\n", uint32To2Part(value))
			fmt.Printf("octal-2-part: %s\n", uint32ToOctal2Part(value))
			fmt.Printf("hex-2-part:   %s\n", uint32ToHex2Part(value))
			fmt.Printf("3-part:       %s\n", uint32To3Part(value))
			fmt.Printf("octal-3-part: %s\n", uint32ToOctal3Part(value))
			fmt.Printf("hex-3-part:   %s\n", uint32ToHex3Part(value))
		}
	case "dotted":
		fmt.Println(uint32ToDotted(value))
	case "decimal":
		fmt.Printf("%d\n", value)
	case "hex":
		fmt.Printf("0x%08x\n", value)
	case "octal":
		fmt.Println(uint32ToOctalDotted(value))
	case "hex-dotted":
		fmt.Println(uint32ToHexDotted(value))
	case "2-part":
		fmt.Println(uint32To2Part(value))
	case "octal-2-part":
		fmt.Println(uint32ToOctal2Part(value))
	case "hex-2-part":
		fmt.Println(uint32ToHex2Part(value))
	case "3-part":
		fmt.Println(uint32To3Part(value))
	case "octal-3-part":
		fmt.Println(uint32ToOctal3Part(value))
	case "hex-3-part":
		fmt.Println(uint32ToHex3Part(value))
	default:
		fmt.Fprintf(os.Stderr, "Unknown format: %s\n\n", format)
		fmt.Fprintf(os.Stderr, "Formats: dotted, decimal, hex, octal, hex-dotted,\n")
		fmt.Fprintf(os.Stderr, "         2-part, octal-2-part, hex-2-part,\n")
		fmt.Fprintf(os.Stderr, "         3-part, octal-3-part, hex-3-part\n")
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, "Usage: ip4 [command] [arguments]\n\n")
	fmt.Fprintf(os.Stderr, "Commands:\n")
	fmt.Fprintf(os.Stderr, "  list [all|names|routers]       List interfaces and their addresses\n")
	fmt.Fprintf(os.Stderr, "  convert <address> [format]     Convert IPv4 address between formats\n")
	fmt.Fprintf(os.Stderr, "  <interface> [field]             Query an interface (default: IPv4)\n")
	fmt.Fprintf(os.Stderr, "\nFields: ip4, ip6/ipv6/6, mac/m, router/r, status/stat/s\n")
}

func cmdList(args []string) {
	mode := ""
	if len(args) == 1 {
		switch args[0] {
		case "all", "names", "routers":
			mode = args[0]
		case "-h", "--help":
			fmt.Fprintf(os.Stderr, "Usage: ip4 list [all|names|routers]\n\n")
			fmt.Fprintf(os.Stderr, "Subcommands:\n")
			fmt.Fprintf(os.Stderr, "  (default)   List interfaces with IPv4 addresses\n")
			fmt.Fprintf(os.Stderr, "  all         Show all details for all interfaces\n")
			fmt.Fprintf(os.Stderr, "  names       Print interface names only\n")
			fmt.Fprintf(os.Stderr, "  routers     Print router addresses\n")
			return
		default:
			fmt.Fprintf(os.Stderr, "Unknown list subcommand: %s\n\n", args[0])
			fmt.Fprintf(os.Stderr, "Usage: ip4 list [all|names|routers]\n")
			os.Exit(1)
		}
	} else if len(args) > 1 {
		fmt.Fprintf(os.Stderr, "Usage: ip4 list [all|names|routers]\n")
		os.Exit(1)
	}

	interfaces, err := net.Interfaces()
	if err != nil {
		log.Fatal("Error getting network interfaces:", err)
	}

	if mode == "names" {
		var names []string
		for _, iface := range interfaces {
			names = append(names, iface.Name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Println(name)
		}
		return
	}

	var results []Interface
	for _, iface := range interfaces {
		info := getInterface(iface)
		if mode != "all" && mode != "routers" && info.IPv4 == "" {
			continue
		}
		results = append(results, info)
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Name < results[j].Name
	})

	if len(results) == 0 {
		if mode == "all" {
			fmt.Println("No network interfaces found")
		} else {
			fmt.Println("No interfaces with IPv4 addresses found")
		}
		os.Exit(1)
	}

	switch mode {
	case "routers":
		for _, info := range results {
			color := getColorForInterface(info.Name)
			coloredName := colorize(info.Name+":", color)
			fmt.Printf("%-20s %s\n", coloredName, info.Router)
		}
	case "all":
		for i, info := range results {
			info.Print()
			if i < len(results)-1 {
				fmt.Println()
			}
		}
	default:
		for _, info := range results {
			color := getColorForInterface(info.Name)
			coloredName := colorize(info.Name+":", color)
			fmt.Printf("%-20s %s\n", coloredName, info.IPv4)
		}
	}
}

func cmdQuery(args []string) {
	interfaceName := args[0]
	info, err := findInterface(interfaceName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %s\n", err)
		os.Exit(1)
	}

	if len(args) == 1 {
		if info.IPv4 != "" {
			fmt.Println(info.IPv4)
		} else {
			fmt.Fprintf(os.Stderr, "Error: interface '%s' has no IPv4 address\n", interfaceName)
			os.Exit(1)
		}
		return
	}

	field := args[1]
	if field == "-h" || field == "--help" || field == "help" {
		fmt.Fprintf(os.Stderr, "Usage: ip4 <interface> [field]\n\n")
		fmt.Fprintf(os.Stderr, "Fields:\n")
		fmt.Fprintf(os.Stderr, "  (default)          IPv4 address\n")
		fmt.Fprintf(os.Stderr, "  ip6, ipv6, 6       IPv6 address\n")
		fmt.Fprintf(os.Stderr, "  mac, m             MAC address\n")
		fmt.Fprintf(os.Stderr, "  router, r          Router/gateway address\n")
		fmt.Fprintf(os.Stderr, "  status, stat, s    Interface status\n")
		fmt.Fprintf(os.Stderr, "  info, all          All details\n")
		return
	}
	if field == "info" || field == "all" {
		info.Print()
		return
	}

	value, ok := info.Field(field)
	if !ok {
		fmt.Fprintf(os.Stderr, "Unknown field: %s\n\n", field)
		fmt.Fprintf(os.Stderr, "Fields: ip4, ip6/ipv6/6, mac/m, router/r, status/stat/s, info/all\n")
		os.Exit(1)
	}
	fmt.Println(value)
}

func main() {
	if len(os.Args) < 2 {
		cmdList(nil)
		return
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "list":
		cmdList(args)
	case "convert":
		cmdConvert(args)
	case "-h", "--help", "help":
		usage()
	default:
		cmdQuery(os.Args[1:])
	}
}
