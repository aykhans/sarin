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

  # Linked into the image root, giving /bin/sarin and /etc/ssl/certs.
  contents = [
    sarin
    cacert
  ];

  # /tmp for -w log files.
  extraCommands = ''
    mkdir -m 1777 tmp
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
