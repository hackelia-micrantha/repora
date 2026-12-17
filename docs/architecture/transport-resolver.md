# Transport Resolver

## Status

Implemented as the runtime boundary between durable provider/path identity and Git transport.

## Ownership

Declarative endpoints identify repositories with:

- `provider`
- provider-relative `path`

The transport resolver owns conversion of that identity into a Git remote. Resolved URLs are runtime state and must not become durable repository identity.

```yaml
repos:
  - id: anthesis
    uid: repo.anthesis
    canonical:
      provider: gitlab
      path: micrantha/anthesis
    mirrors:
      - provider: github
        path: hackelia-micrantha/anthesis
      - provider: bitbucket
        path: micrantha/anthesis
```

At runtime, the default HTTPS resolver produces:

- `https://gitlab.com/micrantha/anthesis.git`
- `https://github.com/hackelia-micrantha/anthesis.git`
- `https://bitbucket.org/micrantha/anthesis.git`

GitHub and GitLab support opt-in SSH via endpoint `transport: ssh`; omission keeps HTTPS as the runtime default. Explicit `transport: https` is also supported. Explicit selection requires provider/path form, not legacy URLs. SSH paths reject shell-significant characters, traversal and option-like prefixes. System Git/OpenSSH identity, host-key trust and noninteractive behavior remain operator prerequisites. Bitbucket Cloud remains HTTPS-only.

## Provider matrix

| Provider | Canonical | Mirror | HTTPS | SSH | Provider-admin posture |
| --- | --- | --- | --- | --- | --- |
| GitLab | yes | yes | yes | yes | unavailable in posture v1 |
| GitHub | no | yes | yes | yes | GET-only metadata supported |
| Bitbucket Cloud | no | yes | yes | no | unavailable in posture v1 |

Bitbucket Server/Data Center and custom provider bases are not supported.

## Bitbucket Cloud path boundary

Bitbucket mirrors must use provider/path form with exactly:

```text
<workspace>/<repository>
```

Nested GitLab-style namespaces are not accepted for Bitbucket. Schemes, credentials, traversal, query/fragment delimiters, backslashes, colons, leading/trailing slashes, and other malformed workspace/repository paths fail closed before Git transport is configured.

## Compatibility

GitHub and GitLab endpoints may temporarily provide `url` instead of `path` where legacy compatibility still applies. This is a bounded compatibility path:

- `path` and `url` are mutually exclusive.
- Legacy URLs are not authoritative identity.
- Credential-bearing URLs are rejected.
- New configuration should use provider-relative paths.
- Bitbucket mirrors do **not** accept legacy URLs; they require provider/path identity.

## Safety

Configuration validation checks provider presence, endpoint ambiguity, role support, and provider-relative path shape. URL construction happens only when status processing prepares Git remotes. Resolver errors identify provider, path, and transport without including credentials.

Repora rejects a new clone whose effective fetch URL differs from its resolved endpoint. When preparing cache remotes, it requires exactly one effective fetch URL and one effective push URL, both matching the resolved endpoint. Stale push URLs, additional URLs, or effective URL rewrites that change the destination fail closed; Repora does not silently remove operator-defined overrides. Push operations recheck the configured fetch and effective push destinations. The operator must use a trusted, exclusively controlled cache and Git/OpenSSH configuration; these checks do not authenticate the credential principal or protect against concurrent malicious local configuration changes.

Bitbucket runtime URLs are credential-free. Credentials remain external to `repora.yaml`, status, plans, execution records, journals, and diagnostics.

Custom provider base URLs, Bitbucket SSH, Bitbucket Server/Data Center, and removal of remaining GitHub/GitLab legacy URL support are separate future work.
