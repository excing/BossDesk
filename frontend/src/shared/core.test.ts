import { describe, expect, test } from 'vitest';
import { pathByRoute, routeByPath, routeFromLocation } from '../app/router/routes';
import { dictionaries } from './i18n/messages';
import { buildQueryString } from './http/client';

describe('frontend core contracts', () => {
  test('routeByPath and pathByRoute are strict inverses', () => {
    for (const [path, route] of Object.entries(routeByPath)) {
      expect(pathByRoute[route]).toBe(path);
    }
    expect(routeFromLocation()).toBe('tasks');
  });

  test('zh-CN and en-US i18n dictionaries stay aligned', () => {
    const zhKeys = Object.keys(dictionaries['zh-CN']).sort();
    const enKeys = Object.keys(dictionaries['en-US']).sort();
    expect(enKeys).toEqual(zhKeys);
  });

  test('buildQueryString omits empty values cleanly', () => {
    expect(buildQueryString({ status: 'ready', assignee_id: '', unread_only: true, empty: undefined })).toBe(
      '?status=ready&unread_only=true',
    );
  });
});
