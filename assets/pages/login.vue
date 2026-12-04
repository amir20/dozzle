<template>
  <!-- Capped rather than fixed: `w-96` plus the hero's own padding is 416px, so a
       384px card horizontally scrolled the login page on every phone. `max-w-full`
       does not save it, because the hero shrinks to fit its content and resolves a
       percentage max-width against a width it is still computing. -->
  <div class="card border-base-content/15 bg-base-200/40 w-full max-w-96 rounded-lg border">
    <div class="card-body gap-6">
      <div class="flex flex-col items-center gap-3 text-center">
        <Logo class="size-12" />
        <h1 class="text-xl font-semibold">{{ $t("title.login") }}</h1>
      </div>

      <InlineNotice v-if="oauthError" type="error" role="alert">{{ $t("error.oauth-failed") }}</InlineNotice>

      <form
        v-if="passwordLogin"
        action=""
        method="post"
        @submit.prevent="onLogin"
        ref="form"
        class="flex flex-col gap-3"
      >
        <!-- The placeholder carries the label, so aria-label keeps it announced. -->
        <label
          class="input bg-base-200 border-base-content/15 focus-within:border-primary h-12 w-full"
          :class="fieldClass"
        >
          <mdi:account class="size-[1.15rem] opacity-45" />
          <input
            type="text"
            name="username"
            :placeholder="$t('label.username')"
            :aria-label="$t('label.username')"
            autocomplete="username"
            autofocus
            required
            :disabled="loading"
          />
        </label>

        <label
          class="input bg-base-200 border-base-content/15 focus-within:border-primary h-12 w-full"
          :class="fieldClass"
        >
          <mdi:key class="size-[1.15rem] opacity-45" />
          <input
            type="password"
            name="password"
            :placeholder="$t('label.password')"
            :aria-label="$t('label.password')"
            autocomplete="current-password"
            required
            :disabled="loading"
          />
        </label>

        <p class="text-error -mt-1 text-sm" v-if="error">{{ $t("error.invalid-auth") }}</p>

        <button class="btn btn-primary mt-1 h-12 font-medium shadow-none" type="submit" :disabled="loading">
          <span class="loading loading-spinner loading-sm" v-if="loading"></span>
          {{ $t("button.login") }}
        </button>
      </form>

      <div class="divider my-0 text-xs opacity-50" v-if="passwordLogin && oauthProviders.length">
        {{ $t("label.or") }}
      </div>

      <div class="flex flex-col gap-2" v-if="oauthProviders.length">
        <a
          v-for="provider in oauthProviders"
          :key="provider.name"
          :href="loginUrlFor(provider)"
          @click="startProvider($event, provider)"
          :aria-busy="pendingProvider === provider.name"
          class="btn border-base-content/15 bg-base-200 hover:border-base-content/25 hover:bg-base-300 h-12 gap-2.5 font-medium shadow-none"
          :class="{
            'pointer-events-none': pendingProvider,
            'opacity-50': pendingProvider && pendingProvider !== provider.name,
          }"
        >
          <!-- The redirect to the provider can take a few seconds on a phone, and
               nothing on the page changes until it lands. The spinner takes the
               icon's place so the button keeps its width. -->
          <span
            v-if="pendingProvider === provider.name"
            class="loading loading-spinner size-[1.15rem] opacity-60"
          ></span>
          <component v-else :is="iconFor(provider.icon)" class="size-[1.15rem] opacity-80" />
          {{ $t("button.login-with", { provider: isolate(provider.name) }) }}
        </a>
      </div>
    </div>
  </div>
</template>

<script lang="ts" setup>
import type { Component } from "vue";
import Logo from "@/logo.svg";
import MdiGithub from "~icons/mdi/github";
import MdiShieldAccount from "~icons/mdi/shield-account";
import MdiLoginVariant from "~icons/mdi/login-variant";

const { t } = useI18n();

setTitle(t("title.login"));

const error = ref(false);
const loading = ref(false);
const form = ref<HTMLFormElement>();
const params = new URLSearchParams(window.location.search);
const oauthError = params.has("error");
const oauthProviders = config.oauthProviders ?? [];
// Absent when no OAuth provider is configured, in which case the password form is
// the only way in and always shows.
const passwordLogin = config.passwordLogin ?? true;

// The provider whose sign in the browser is navigating to.
const pendingProvider = ref<string>();
// Safari restores the page from its back-forward cache when the user comes back
// from the provider, spinner and all, so clear it whenever the page is shown again.
useEventListener(window, "pageshow", () => (pendingProvider.value = undefined));

// Bad credentials are a property of the pair, so both fields turn red together.
const fieldClass = computed(() => (error.value ? "border-error focus-within:border-error" : ""));

// unplugin-icons resolves icons at compile time, so map the backend's icon id explicitly.
const icons: Record<string, Component> = {
  "mdi:github": MdiGithub,
  "mdi:shield-account": MdiShieldAccount,
};

function iconFor(icon: string): Component {
  return icons[icon] ?? MdiLoginVariant;
}

// loginUrl is already prefixed with base by the backend, so it is used as is.
function loginUrlFor({ loginUrl }: { loginUrl: string }) {
  const redirectUrl = params.get("redirectUrl");
  return redirectUrl ? `${loginUrl}&redirectUrl=${encodeURIComponent(redirectUrl)}` : loginUrl;
}

// Every navigation off this page replaces it rather than pushing, so a back swipe
// after signing in returns to wherever the user was before, not to a login form
// they have already filled in.
function startProvider(event: MouseEvent, provider: { name: string; loginUrl: string }) {
  // A modified click is asking for a new tab, which leaves this page where it is.
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  event.preventDefault();
  pendingProvider.value = provider.name;
  window.location.replace(loginUrlFor(provider));
}

// Under oidc this page is one button, so go straight to the provider instead.
// simple can end up with one button too (one provider, no passwords in
// users.yml), but that page has always been there and is left alone. It still shows after a failed callback (or
// it would loop), right after logout (or the user is signed straight back in),
// when it already redirected moments ago (a session that did not stick), and on
// ?direct for reaching it when the provider is misconfigured. Order matters:
// the logout mark is consumed on every visit, the redirect claim only when the
// rest allow one.
const loggedOut = consumeLoggedOut();
if (
  config.authProvider === "oidc" &&
  oauthProviders.length === 1 &&
  !oauthError &&
  !params.has("direct") &&
  !loggedOut &&
  claimAutoLogin()
) {
  pendingProvider.value = oauthProviders[0].name;
  window.location.replace(loginUrlFor(oauthProviders[0]));
}

async function onLogin() {
  loading.value = true;
  const response = await fetch(withBase("/api/token"), {
    body: new FormData(form.value),
    method: "POST",
  });

  if (response.status == 200) {
    error.value = false;
    window.location.replace(safeRedirect(params.get("redirectUrl"), config.base, window.location.origin));
  } else {
    error.value = true;
  }
  loading.value = false;
}
</script>
<route lang="yaml">
meta:
  layout: splash
</route>
