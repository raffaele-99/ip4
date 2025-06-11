package main

import (
	"bufio"
	"flag"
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

func main() {
	// Define flags
	var showAll bool
	var showNames bool
	var showRouter bool
	flag.BoolVar(&showAll, "a", false, "show all details (IPv4, IPv6, MAC, router, status)")
	flag.BoolVar(&showNames, "n", false, "print interface names only")
	flag.BoolVar(&showRouter, "r", false, "print router addresses")
	flag.Parse()

	// Get remaining arguments after flags
	args := flag.Args()

	interfaces, err := net.Interfaces()
	if err != nil {
		log.Fatal("Error getting network interfaces:", err)
	}

	// Case 1: ip4 -n (just print all interface names)
	if showNames && len(args) == 0 {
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

	// Case 2: ip4 -r <interface> (print router for specific interface)
	if showRouter && len(args) == 1 {
		interfaceName := args[0]
		found := false

		for _, iface := range interfaces {
			if iface.Name == interfaceName {
				found = true
				router := getRouterForInterface(iface.Name)
				if router != "" {
					fmt.Println(router)
				} else {
					fmt.Fprintf(os.Stderr, "Error: no router found for interface '%s'\n", interfaceName)
					os.Exit(1)
				}
				break
			}
		}

		if !found {
			fmt.Fprintf(os.Stderr, "Error: interface '%s' not found\n", interfaceName)
			os.Exit(1)
		}
		return
	}

	// Case 3: ip4 <interface> or ip4 <interface> -a
	if len(args) == 1 && !showRouter {
		interfaceName := args[0]
		found := false

		for _, iface := range interfaces {
			if iface.Name == interfaceName {
				found = true
				ipv4, ipv6, mac, status, router := getInterfaceDetails(iface)

				if showAll {
					// ip4 <interface> -a: show all details for specific interface
					printInterfaceDetails(iface.Name, ipv4, ipv6, mac, status, router)
				} else {
					// ip4 <interface>: just print the IPv4 address
					if ipv4 != "" {
						fmt.Println(ipv4)
					} else {
						fmt.Fprintf(os.Stderr, "Error: interface '%s' has no IPv4 address\n", interfaceName)
						os.Exit(1)
					}
				}
				break
			}
		}

		if !found {
			fmt.Fprintf(os.Stderr, "Error: interface '%s' not found\n", interfaceName)
			os.Exit(1)
		}
		return
	}

	// Case 4: ip4, ip4 -a, or ip4 -r (show all interfaces)
	// Store results to sort them
	var results []struct {
		name   string
		ipv4   string
		ipv6   []string
		mac    string
		status string
		router string
	}

	for _, iface := range interfaces {
		ipv4, ipv6, mac, status, router := getInterfaceDetails(iface)

		// For default mode (without -a), only include interfaces with IPv4
		if !showAll && !showRouter && ipv4 == "" {
			continue
		}

		results = append(results, struct {
			name   string
			ipv4   string
			ipv6   []string
			mac    string
			status string
			router string
		}{iface.Name, ipv4, ipv6, mac, status, router})
	}

	// Sort results for consistent output
	sort.Slice(results, func(i, j int) bool {
		return strings.Compare(results[i].name, results[j].name) < 0
	})

	if len(results) == 0 {
		if showAll {
			fmt.Println("No network interfaces found")
		} else {
			fmt.Println("No interfaces with IPv4 addresses found")
		}
		os.Exit(1)
	}

	// Print results
	if showRouter && !showAll {
		// ip4 -r: show router addresses for all interfaces
		for _, result := range results {
			color := getColorForInterface(result.name)
			coloredName := colorize(result.name+":", color)
			fmt.Printf("%-20s %s\n", coloredName, result.router)
		}
	} else if showAll {
		// ip4 -a: show all details for all interfaces
		for i, result := range results {
			printInterfaceDetails(result.name, result.ipv4, result.ipv6, result.mac, result.status, result.router)
			if i < len(results)-1 {
				fmt.Println() // Add blank line between interfaces
			}
		}
	} else {
		// ip4: show name and IPv4 in compact format
		for _, result := range results {
			color := getColorForInterface(result.name)
			coloredName := colorize(result.name+":", color)
			fmt.Printf("%-20s %s\n", coloredName, result.ipv4)
		}
	}
}
