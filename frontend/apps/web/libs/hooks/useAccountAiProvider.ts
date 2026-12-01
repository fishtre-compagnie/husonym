// Whether the account has an AI provider set up, which describing a transformer in words
// needs. No account has one yet: the settings that hold its API key come later. The
// screens read this hook alone, so plugging the account's provider in changes nothing else.
export function useAccountAiProvider(): {
  isConfigured: boolean;
  isLoading: boolean;
} {
  return { isConfigured: false, isLoading: false };
}
