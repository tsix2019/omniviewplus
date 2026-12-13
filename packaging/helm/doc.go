// Package helm holds no code. Its tests render the chart in
// packaging/helm/omniviewplus with helm and check the security properties
// of the hub StatefulSet and the agent DaemonSet against allow-lists, in the
// manner of packaging/nas. packaging/helm/test.sh lints the chart and
// validates the renders against the Kubernetes schemas.
package helm
