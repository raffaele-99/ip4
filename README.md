# ip4

![](img/example.png)

## install
```
make install
```

## usage
```
ip4 [options] [interface]

OPTIONS
    -a    show all details (IPv4, IPv6, MAC, router, status)
    -n    list interface names only  
    -r    print router address instead

EXAMPLES
    ip4              # list ipv4 of all interfaces
    ip4 eth0         # print ipv4 for eth0
    ip4 -a eth0      # print ipv4, ipv6, mac, router, and status for eth0
    ip4 -r eth0      # print router for eth0
```