// Linux socket adapter for standalone downloaders under Stash's Unix-only seccomp policy.
// Only the configured HTTP proxy endpoint maps to the Go proxy socket.
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <errno.h>
#include <netinet/tcp.h>
#include <sys/socket.h>
#include <sys/syscall.h>
#include <sys/un.h>
#include <unistd.h>

int socket(int family, int type, int protocol) {
    if (family == AF_INET && (type & ~(SOCK_CLOEXEC | SOCK_NONBLOCK)) == SOCK_STREAM
        && (protocol == 0 || protocol == IPPROTO_TCP)) {
        return syscall(SYS_socket, AF_UNIX, type, 0);
    }
    if (family == AF_UNIX)
        return syscall(SYS_socket, family, type, protocol);
    errno = EAFNOSUPPORT;
    return -1;
}

int connect(int fd, const struct sockaddr *addr, socklen_t len) {
    if (addr && len >= sizeof(struct sockaddr_in) && addr->sa_family == AF_INET) {
        const struct sockaddr_in *peer = (const struct sockaddr_in *)addr;
        if (peer->sin_addr.s_addr == htonl(INADDR_LOOPBACK) && peer->sin_port == htons(18493)) {
            const struct sockaddr_un proxy = {.sun_family = AF_UNIX, .sun_path = "/tmp/stash.sock"};
            return syscall(SYS_connect, fd, &proxy, sizeof(proxy));
        }
    }
    errno = EACCES;
    return -1;
}

int setsockopt(int fd, int level, int option, const void *value, socklen_t len) {
    // Unix streams have no TCP packet coalescing to toggle.
    if (level == IPPROTO_TCP && option == TCP_NODELAY)
        return 0;
    return syscall(SYS_setsockopt, fd, level, option, value, len);
}
