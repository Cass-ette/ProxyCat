# Routecheck

An ad-free, self-hostable IP and network-route report. It lets visitors inspect the browser's current public egress, shows provider-backed network identity, and tests basic reachability to selected services.

## Run locally

```sh
python3 -m http.server 4175 --bind 127.0.0.1 --directory ipcheck
```

Open `http://localhost:4175` and choose an IP lookup or a connectivity test. Both are started by the visitor.

## Data and privacy

- Lookups go from the browser directly to `ipwho.is`, with IPinfo as a fallback. IPQuery receives the reported IP for risk scoring. Search history is not saved.
- Service probes go directly from the browser to their named destinations. They test transport reachability only, not account status, API quota, or regional eligibility.
- The local world map uses [public-domain Natural Earth data](https://www.naturalearthdata.com/about/terms-of-use/) from [1:110m Land](https://github.com/nvkelso/natural-earth-vector/blob/master/geojson/ne_110m_land.geojson).
- The page has no application backend or analytics. Static hosting access logs are controlled by the operator. A static HTTPS host can serve this directory directly.
- The purity panel displays a local 0–100 risk estimate that combines IPQuery signals with available network attributes. A provider response of zero is not treated as proof that the address is clean. Detection cards show unavailable data separately. ASN traffic is linked to ASNBase.

The files in this directory are licensed under the MIT License. The parent ProxyCat repository has a separate license.
