import { mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { settingsDefaults } from '@/config/defaults';
import { InputControl } from '@/components/settings';
import type { SettingsData } from '@/types/settings';
import ReaderIntegrationSettings from './ReaderIntegrationSettings.vue';
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }));
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ theme: 'light', startFreshRSSStatusPolling: vi.fn() }),
}));
afterEach(() => vi.unstubAllGlobals());
describe('independent reader settings', () => {
  it('edits Miniflux credentials without overwriting the configured FreshRSS account', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Response.json({ last_sync_time: null }))
    );
    const settings = {
      ...settingsDefaults,
      freshrss_enabled: true,
      miniflux_enabled: true,
      freshrss_server_url: 'https://fresh.example',
      freshrss_username: 'fresh-user',
      miniflux_server_url: 'https://mini.example',
      miniflux_api_key: 'old-mini-key',
    } as SettingsData;
    const wrapper = mount(ReaderIntegrationSettings, { props: { settings, provider: 'miniflux' } });
    const inputs = wrapper.findAllComponents(InputControl);
    expect(inputs).toHaveLength(2);
    const url = inputs[0];
    expect(url.props('modelValue')).toBe('https://mini.example');
    url.vm.$emit('update:modelValue', 'https://new-mini.example');
    const updated = wrapper.emitted('update:settings')?.[0][0] as SettingsData;
    expect(updated.miniflux_server_url).toBe('https://new-mini.example');
    expect(updated.freshrss_server_url).toBe('https://fresh.example');
    expect(updated.freshrss_username).toBe('fresh-user');
    expect(updated.freshrss_enabled).toBe(true);

    const apiKey = inputs[1];
    expect(apiKey.props('modelValue')).toBe('old-mini-key');
    apiKey.vm.$emit('update:modelValue', 'new-mini-key');
    const updatedKey = wrapper.emitted('update:settings')?.[1][0] as SettingsData;
    expect(updatedKey.miniflux_api_key).toBe('new-mini-key');
    expect(updatedKey.freshrss_server_url).toBe('https://fresh.example');
    expect(updatedKey.freshrss_username).toBe('fresh-user');
    wrapper.unmount();
  });

  it('keeps username and Google Reader password fields for FreshRSS', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Response.json({ last_sync_time: null }))
    );
    const settings = {
      ...settingsDefaults,
      freshrss_enabled: true,
      freshrss_server_url: 'https://fresh.example',
      freshrss_username: 'fresh-user',
      freshrss_api_password: 'fresh-password',
    } as SettingsData;
    const wrapper = mount(ReaderIntegrationSettings, { props: { settings, provider: 'freshrss' } });
    const inputs = wrapper.findAllComponents(InputControl);
    expect(inputs).toHaveLength(3);
    expect(inputs[1].props('modelValue')).toBe('fresh-user');
    expect(inputs[2].props('modelValue')).toBe('fresh-password');
    inputs[1].vm.$emit('update:modelValue', 'new-user');
    const updated = wrapper.emitted('update:settings')?.[0][0] as SettingsData;
    expect(updated.freshrss_username).toBe('new-user');
    expect(updated.freshrss_api_password).toBe('fresh-password');
    wrapper.unmount();
  });
});
