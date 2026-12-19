// Apply the network policy before exec so it also covers child processes.
#include <errno.h>
#include <seccomp.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <unistd.h>

int main(int argc, char **argv) {
    if (argc < 2)
        return 2;
    const char *path;
    if (strcmp(argv[1], "yt-dlp") == 0)
        path = "/usr/local/bin/yt-dlp";
    else if (strcmp(argv[1], "gallery-dl") == 0) {
        path = "/usr/local/bin/gallery-dl";
        // The standalone archive loads shared libraries from its private temp directory.
        const char *tmp = getenv("TMPDIR");
        const char prefix[] = "/run/stash-gallery/job-";
        if ((!tmp || strncmp(tmp, prefix, sizeof(prefix) - 1) != 0 ||
             strchr(tmp + sizeof(prefix) - 1, '/')) &&
            access("/run/stash-gallery", W_OK) == 0 &&
            setenv("TMPDIR", "/run/stash-gallery", 1) != 0)
            return 1;
    } else
        return 2;

    scmp_filter_ctx filter = seccomp_init(SCMP_ACT_ALLOW);
    if (!filter ||
        seccomp_rule_add(filter, SCMP_ACT_ERRNO(EPERM), SCMP_SYS(socket), 1,
                         SCMP_A0(SCMP_CMP_NE, AF_UNIX, 0)) < 0 ||
        seccomp_rule_add(filter, SCMP_ACT_ERRNO(EPERM), SCMP_SYS(io_uring_setup), 0) < 0 ||
        seccomp_load(filter) < 0)
        return 1;
    seccomp_release(filter);
    if (setenv("LD_PRELOAD", "/opt/stash/media-proxy.so", 1) != 0)
        return 1;
    execv(path, argv + 1);
    return errno == ENOENT ? 127 : 126;
}
