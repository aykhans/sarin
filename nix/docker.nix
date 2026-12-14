{
  dockerTools,
  cacert,
  sarin,
  created ? "1970-01-01T00:00:01Z",
}:

# One layer per store path, so a release only replaces the sarin layer.
dockerTools.buildLayeredImage {
  name = "sarin";
  tag = "v${sarin.version}";
  inherit created;

  # Linked into the image root, giving /bin/sarin, /etc/ssl/certs and /etc/passwd.
  contents = [
    sarin
    cacert
    # The users the old distroless image had, so --user nonroot keeps working.
    (dockerTools.fakeNss.override {
      extraPasswdLines = [ "nonroot:x:65532:65532:nonroot:/home/nonroot:/sbin/nologin" ];
      extraGroupLines = [ "nonroot:x:65532:" ];
    })
  ];

  # /tmp for -w log files, and a home owned by nonroot.
  fakeRootCommands = ''
    mkdir -m 1777 tmp
    mkdir -p -m 700 home/nonroot
    chown 65532:65532 home/nonroot
  '';

  config = {
    Entrypoint = [ "/bin/sarin" ];
    WorkingDir = "/";
    Env = [
      "SSL_CERT_FILE=${cacert}/etc/ssl/certs/ca-bundle.crt"
      "TERM=xterm-256color"
      "COLORTERM=truecolor"
    ];
  };
}
