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

func getInterfaceDetails(iface net.Interface) (string, []string, string, string, string) {
	addrs, err := iface.Addrs()
	if err != nil {
		return "", nil, "", "unknown", ""
	}

	var ipv4Addr string
	var ipv6Addrs []string

	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok {
			if ipNet.IP.To4() != nil {
				if ipv4Addr == "" { // Take the first IPv4 address
					ipv4Addr = ipNet.IP.String()
				}
			} else if ipNet.IP.To16() != nil {
				// Filter out link-local addresses for cleaner output
				if !ipNet.IP.IsLinkLocalUnicast() {
					ipv6Addrs = append(ipv6Addrs, ipNet.IP.String())
				}
			}
		}
	}

	// Get MAC address
	macAddr := iface.HardwareAddr.String()
	if macAddr == "" {
		macAddr = "none"
	}

	// Determine status based on flags
	status := "down"
	if iface.Flags&net.FlagUp != 0 {
		if iface.Flags&net.FlagRunning != 0 {
			status = "up"
		} else {
			status = "up (no carrier)"
		}
	}

	// Get router/gateway
	router := getRouterForInterface(iface.Name)
	if router == "" {
		router = "none"
	}

	return ipv4Addr, ipv6Addrs, macAddr, status, router
}

func printInterfaceDetails(name string, ipv4 string, ipv6 []string, mac string, status string, router string) {
	color := getColorForInterface(name)
	coloredName := colorize(name, color)

	fmt.Printf("%s\n", coloredName)

	if ipv4 != "" {
		fmt.Printf("  IPv4:   %s\n", ipv4)
	} else {
		fmt.Printf("  IPv4:   none\n")
	}

	if len(ipv6) > 0 {
		fmt.Printf("  IPv6:   %s\n", strings.Join(ipv6, ", "))
	} else {
		fmt.Printf("  IPv6:   none\n")
	}

	fmt.Printf("  MAC:    %s\n", mac)
	fmt.Printf("  Router: %s\n", router)
	fmt.Printf("  Status: %s\n", status)
}

func findInterface(name string) (*net.Interface, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("error getting network interfaces: %w", err)
	}
	for _, iface := range interfaces {
		if iface.Name == name {
			return &iface, nil
		}
	}
	return nil, fmt.Errorf("interface '%s' not found", name)
}

func usage() {
	fmt.Fprintf(os.Stderr, "Usage: ip4 <command> [arguments]\n\n")
	fmt.Fprintf(os.Stderr, "Commands:\n")
	fmt.Fprintf(os.Stderr, "  list [all|names|routers]  List interfaces and their addresses\n")
	fmt.Fprintf(os.Stderr, "  print <interface>         Print the IPv4 address for an interface\n")
	fmt.Fprintf(os.Stderr, "  info <interface>          Print detailed information about an interface\n")
	fmt.Fprintf(os.Stderr, "\nRun 'ip4 <command> -h' for more information on a command.\n")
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

	type ifaceResult struct {
		name   string
		ipv4   string
		ipv6   []string
		mac    string
		status string
		router string
	}

	var results []ifaceResult
	for _, iface := range interfaces {
		ipv4, ipv6, mac, status, router := getInterfaceDetails(iface)
		if mode != "all" && mode != "routers" && ipv4 == "" {
			continue
		}
		results = append(results, ifaceResult{iface.Name, ipv4, ipv6, mac, status, router})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].name < results[j].name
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
		for _, result := range results {
			color := getColorForInterface(result.name)
			coloredName := colorize(result.name+":", color)
			fmt.Printf("%-20s %s\n", coloredName, result.router)
		}
	case "all":
		for i, result := range results {
			printInterfaceDetails(result.name, result.ipv4, result.ipv6, result.mac, result.status, result.router)
			if i < len(results)-1 {
				fmt.Println()
			}
		}
	default:
		for _, result := range results {
			color := getColorForInterface(result.name)
			coloredName := colorize(result.name+":", color)
			fmt.Printf("%-20s %s\n", coloredName, result.ipv4)
		}
	}
}

func cmdPrint(args []string) {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "Usage: ip4 print <interface>\n")
		os.Exit(1)
	}

	interfaceName := args[0]
	iface, err := findInterface(interfaceName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %s\n", err)
		os.Exit(1)
	}

	ipv4, _, _, _, _ := getInterfaceDetails(*iface)
	if ipv4 != "" {
		fmt.Println(ipv4)
	} else {
		fmt.Fprintf(os.Stderr, "Error: interface '%s' has no IPv4 address\n", interfaceName)
		os.Exit(1)
	}
}

func cmdInfo(args []string) {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "Usage: ip4 info <interface>\n")
		os.Exit(1)
	}

	interfaceName := args[0]
	iface, err := findInterface(interfaceName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %s\n", err)
		os.Exit(1)
	}

	ipv4, ipv6, mac, status, router := getInterfaceDetails(*iface)
	printInterfaceDetails(iface.Name, ipv4, ipv6, mac, status, router)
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
	case "print":
		cmdPrint(args)
	case "info":
		cmdInfo(args)
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", cmd)
		usage()
		os.Exit(1)
	}
}
