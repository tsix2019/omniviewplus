# OmniViewPlus Hub

[OmniViewPlus](https://github.com/tsix2019/omniviewplus) is a lightweight self-hosted server monitor.
The hub stores the metrics that OmniViewPlus agents send, shows them in a web panel,
evaluates alert rules and sends notifications. It runs as a non-root user (568 by default).

After the first start, open the web UI and create the administrator account.
Other hub settings (for example `OVP_TRUSTED_PROXIES` behind a reverse proxy, or
`OVP_UPDATE_CHECK=false`) go into Additional Environment Variables; see the hub
configuration reference.

Documentation: https://tsix2019.github.io/omniviewplus/guide/install-truenas
