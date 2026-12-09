import type { GlobalThemeOverrides } from 'naive-ui';

const sharedFont =
  '-apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "Hiragino Sans GB", "Inter", "Microsoft YaHei", sans-serif';

export const kikoBotDarkThemeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: '#4F9AFF',
    primaryColorHover: '#3B89F6',
    primaryColorPressed: '#2570DC',
    primaryColorSuppl: '#6CB0FF',
    textColorBase: '#EFEFEF',
    textColor1: '#EFEFEF',
    textColor2: '#B3B3B3',
    textColor3: '#7C7C7C',
    placeholderColor: '#686868',
    bodyColor: '#121212',
    cardColor: '#1B1B1B',
    modalColor: '#1B1B1B',
    popoverColor: '#222222',
    inputColor: '#232323',
    inputColorDisabled: '#1A1A1A',
    borderColor: 'rgba(255, 255, 255, 0.1)',
    dividerColor: 'rgba(255, 255, 255, 0.07)',
    hoverColor: 'rgba(255, 255, 255, 0.06)',
    borderRadius: '10px',
    fontFamily: sharedFont,
  },
  Button: {
    textColorPrimary: '#FFFFFF',
    textColorHoverPrimary: '#FFFFFF',
    textColorPressedPrimary: '#FFFFFF',
    textColorFocusPrimary: '#FFFFFF',
    borderRadiusSmall: '999px',
    borderRadiusMedium: '10px',
  },
  Card: {
    color: '#1B1B1B',
    borderRadius: '16px',
    borderColor: 'rgba(255, 255, 255, 0.08)',
  },
  Modal: {
    color: '#1B1B1B',
    borderRadius: '18px',
  },
  Popover: {
    color: '#222222',
    borderRadius: '14px',
  },
  Tooltip: {
    color: '#2B2B2B',
    textColor: '#F0F0F0',
    borderRadius: '8px',
  },
};

export const kikoBotLightThemeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: '#2F7DF4',
    primaryColorHover: '#1E6BE0',
    primaryColorPressed: '#1759BD',
    primaryColorSuppl: '#4F9AFF',
    textColorBase: '#111113',
    textColor1: '#111113',
    textColor2: '#48484D',
    textColor3: '#76767D',
    placeholderColor: '#9A9AA2',
    bodyColor: '#FFFFFF',
    cardColor: '#FFFFFF',
    modalColor: '#FFFFFF',
    popoverColor: '#FFFFFF',
    borderColor: 'rgba(0, 0, 0, 0.1)',
    dividerColor: 'rgba(0, 0, 0, 0.07)',
    borderRadius: '10px',
    fontFamily: sharedFont,
  },
  Card: {
    borderRadius: '16px',
    borderColor: 'rgba(0, 0, 0, 0.09)',
  },
  Modal: {
    borderRadius: '18px',
  },
};

export const kikoBotThemeOverrides = kikoBotDarkThemeOverrides;
