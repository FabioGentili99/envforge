# A stand-in for a remote Docker host (a Raspberry Pi) for testing multi-host features
# without hardware: its own Docker daemon (Docker-in-Docker) reached over SSH (ADR-0037).
FROM docker:27.5-dind
RUN apk add --no-cache --upgrade openssh-server openssh-client \
 && ssh-keygen -A \
 && sed -i 's/^#\?PermitRootLogin.*/PermitRootLogin prohibit-password/; s/^#\?PasswordAuthentication.*/PasswordAuthentication no/' /etc/ssh/sshd_config \
 && mkdir -p /root/.ssh && chmod 700 /root/.ssh
COPY entrypoint.sh /usr/local/bin/remote-host-entrypoint
RUN chmod +x /usr/local/bin/remote-host-entrypoint
EXPOSE 22
ENTRYPOINT ["remote-host-entrypoint"]
