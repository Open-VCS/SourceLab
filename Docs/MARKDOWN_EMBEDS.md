# Markdown embeds

In **Administration → Settings → General → Markdown embeds**, enable embedded
content and select **YouTube** and/or **Figma**. All three settings are off by
default and can be changed without restarting. The same settings live under
`[markdown_embeds]` in `versionlab.toml`:

```toml
[markdown_embeds]
enabled = true
youtube_enabled = true
figma_enabled = false
```

Use a supported HTTPS link in its own Markdown paragraph, for example:

```markdown
[Video](https://www.youtube.com/watch?v=jNQXAC9IVRw)

[Design](https://www.figma.com/design/nrPSsILSYjesyc5UHjYYa4)
```

YouTube watch, shortened, shorts, live and player URLs are supported for
individual videos. Figma Design, FigJam boards, and prototypes are supported.
The embed uses the file ID only, not share query parameters or page, node,
and playback-position parameters. The original link remains available, with
its original parameters, if a provider limits access, the content cannot be
embedded, or a particular page or timestamp is needed.

VersionLab does not fetch the content server-side. Browsers do not contact the
provider or request a thumbnail until a viewer explicitly presses **Load**;
provider content then renders in a sandboxed frame. The provider receives
the visitor’s IP address. YouTube receives the VersionLab origin (not the
page path or query) to identify its privacy-enhanced player; VersionLab does
not send a referrer for Figma. Provider scripts run only inside their frames
and may process information under the provider’s privacy policy. Figma
sharing rules still apply and viewers may need to open the original link to
sign in. Raw iframe markup is not accepted, and the existing Markdown image
policy is unchanged.

Disable the main toggle to stop all new embed opens or disable providers
independently. Already opened third-party frames may remain until the viewer
closes them or leaves the page. If a reverse proxy adds its own
`Content-Security-Policy`, it must permit the provider’s framing origins:
`https://www.youtube-nocookie.com` for YouTube and
`https://embed.figma.com` plus `https://www.figma.com` for Figma’s official
interstitial and fallback viewer.
