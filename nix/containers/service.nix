{
  pkgs,
  package,
  imageTag ? "latest",
}:
pkgs.dockerTools.buildImage {
  name = "gothreads";
  tag = imageTag;
  created = "now";
  copyToRoot = pkgs.buildEnv {
    name = "image-root";
    paths = [
      package
      pkgs.cacert
    ];
    pathsToLink = [ "/bin" ];
  };
  config = {
    ExposedPorts = {
      "8567/tcp" = { };
    };
    Cmd = [ "${package}/bin/gothreads" ];
    Env = [
      "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
      "SSL_CERT_DIR=${pkgs.cacert}/etc/ssl/certs/"
    ];
    Labels = {
      service = "gothreads";
    };
  };
}
