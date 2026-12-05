# rtpengine (Sipwise) mr13.2 on Debian bookworm, userspace forwarding.
# For kernel-mode forwarding use the native image (see image/), which loads
# the xt_RTPENGINE module on the host.
FROM fonoster/rtpengine@sha256:58583aba9ecea91936044c3d9b10150a121f92c836e5b9c28b4e37e56c8c3448
COPY supervise.sh /usr/local/bin/supervise.sh
ENTRYPOINT ["/usr/local/bin/supervise.sh"]
