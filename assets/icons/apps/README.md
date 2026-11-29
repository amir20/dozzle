# App Icons

Logos shown next to containers whose image Dozzle recognizes. Most files here are vendored from [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons), and the filename without its extension is the slug. `assets/utils/appIcons.ts` maps an image reference to a slug.

`magpie.webp` comes from [Magpie's official icon](https://github.com/yetone/magpie/blob/64aaf421ac39fb2a2dab8c9df1f7729c8e39b4e8/site/public/img/icon-256.png), resized to 64px and encoded as WebP (quality 80, method 6). Magpie is [MIT licensed](https://github.com/yetone/magpie/blob/64aaf421ac39fb2a2dab8c9df1f7729c8e39b4e8/LICENSE).

`zluggish.svg` comes from [Zluggish's official artwork](https://github.com/zluggish/zluggish/blob/cc53eaef0e82f3fba7be5839377f11f024029259/media/zluggish.svg). The Zluggish repository is [AGPL-3.0 licensed](https://github.com/zluggish/zluggish/blob/cc53eaef0e82f3fba7be5839377f11f024029259/LICENSE).

`dnscrypt-proxy.webp` comes from [DNSCrypt's official artwork](https://github.com/DNSCrypt/dnscrypt-proxy/blob/a6aef0cf3f349c48f43037160b1ad40471a708b2/dnscrypt-logo.svg), rendered at 64px high and encoded as WebP (quality 80, method 6). The DNSCrypt repository is [ISC licensed](https://github.com/DNSCrypt/dnscrypt-proxy/blob/a6aef0cf3f349c48f43037160b1ad40471a708b2/LICENSE).

The repo ships an `add-app-icon` skill in `.claude/skills/`. To add icons with an AI coding agent, paste this prompt and fill in the images:

```
Use the add-app-icon skill in .claude/skills/add-app-icon/SKILL.md to add app icons
for these container images: <image1>, <image2>
```
