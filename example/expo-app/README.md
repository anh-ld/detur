# detur example app

Expo SDK 57 + patched `@swmansion/react-native-detour` → local detur. All 5 SDK calls:

- **match-link**: `DetourProvider` → `getDeferredLink` on first launch. Shows link, or organic (404 → null).
- **resolve-short, universal-link-click**: `app/+native-intent.tsx` host matcher (resolve mode).
- **event, retention**: home buttons → `DetourAnalytics.logEvent`, `logRetention`.

## Run

1. Start detur on `http://localhost:8080`.
2. Create an app in the portal and copy `appID` + `apiKey`.
3. Run `cp .env.example .env` and fill `EXPO_PUBLIC_DETOUR_APP_ID` and `EXPO_PUBLIC_DETOUR_API_KEY`.
4. Run `bun install` (Bun 1.4.4) to apply `patches/` via `patchedDependencies`.
5. Run `bun run ios` (Expo Go SDK 57) or `bun run start`.

## Notes

- Physical device: patch `localhost:8080` → LAN IP, reinstall.
- Deferred flow: clean install each run (SDK stores first launch).
- Universal/App Links need HTTPS + `.well-known`. `localhost` tests scheme/intent only.
