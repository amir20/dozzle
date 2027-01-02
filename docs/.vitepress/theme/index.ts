// https://vitepress.dev/guide/custom-theme
import { h } from "vue";
import DefaultTheme from "vitepress/theme";
import { Icon, addIcon } from "@iconify/vue";
import dockerSvg from "../../../assets/icons/apps/docker.svg?raw";

import "@fontsource-variable/playfair-display";
import "./style.css";
import HeroDemo from "./components/HeroDemo.vue";
import HeroAnnouncement from "./components/HeroAnnouncement.vue";
import BuyMeCoffee from "./components/BuyMeCoffee.vue";
import Stats from "./components/Stats.vue";
import HeroTrust from "./components/HeroTrust.vue";
import Supported from "./components/Supported.vue";
import InstallCommand from "./components/InstallCommand.vue";
import TourVideo from "./components/TourVideo.vue";
import WhyDozzle from "./components/WhyDozzle.vue";
import Testimonials from "./components/Testimonials.vue";
import FinalCta from "./components/FinalCta.vue";
import SponsoredBy from "./components/SponsoredBy.vue";
import V12Notice from "./components/V12Notice.vue";
import IPhoneShowcase from "./components/IPhoneShowcase.vue";

// Docker's 2026 symbol, shared with the app's icon so there is one copy of it.
// Iconify sets (mdi, simple-icons) still ship the old whale.
const [, left, top, width, height] = dockerSvg.match(/viewBox="([^ ]+) ([^ ]+) ([^ ]+) ([^"]+)"/)!.map(Number);
addIcon("dozzle:docker", {
  body: dockerSvg.replace(/^[\s\S]*?<svg[^>]*>|<\/svg>\s*$/g, "").replace(/fill="#000000"/g, 'fill="currentColor"'),
  left,
  top,
  width,
  height,
});

export default {
  ...DefaultTheme,
  Layout: () => {
    return h(DefaultTheme.Layout, null, {
      "home-hero-info-before": () => h(HeroAnnouncement),
      "home-hero-image": () => h(HeroDemo),
      "doc-before": () => h(V12Notice),
      "sidebar-nav-after": () => h(BuyMeCoffee),
      "home-hero-actions-after": () => [h(TourVideo), h(Stats), h(HeroTrust)],
      "home-hero-after": () => [h(InstallCommand), h(Supported)],
      "home-features-after": () => [h(IPhoneShowcase), h(WhyDozzle), h(Testimonials), h(FinalCta), h(SponsoredBy)],
    });
  },
  enhanceApp(ctx) {
    DefaultTheme.enhanceApp(ctx);
    ctx.app.component("Icon", Icon);
  },
};
