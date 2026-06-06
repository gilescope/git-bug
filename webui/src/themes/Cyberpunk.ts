import { createTheme } from '@mui/material/styles';

// Phosphor-green cyberpunk theme
const cyberpunkTheme = createTheme({
  palette: {
    mode: 'dark',
    background: {
      default: 'transparent',
      paper: 'rgba(3, 8, 6, 0.82)',
    },
    primary: {
      dark: '#030806',
      main: '#0d2a18',
      light: '#143e22',
      contrastText: '#6dff8c',
    },
    secondary: {
      main: '#ffb04a',
      contrastText: '#030806',
    },
    error: {
      main: '#ff3d3d',
      dark: '#c01c1c',
    },
    success: {
      main: '#6dff8c',
      contrastText: '#030806',
    },
    info: {
      main: '#5fd2ff',
      contrastText: '#030806',
    },
    text: {
      primary: '#e6f0e9',
      secondary: '#6dff8c',
      disabled: '#2d6a3d',
    },
    divider: 'rgba(109, 255, 140, 0.2)',
  },
  typography: {
    fontFamily: "'JuliaMono', 'JetBrains Mono', 'SF Mono', Menlo, Consolas, monospace",
    h1: { fontFamily: "'EB Garamond', 'Cormorant Garamond', Georgia, serif" },
    h2: { fontFamily: "'EB Garamond', 'Cormorant Garamond', Georgia, serif" },
    h3: { fontFamily: "'EB Garamond', 'Cormorant Garamond', Georgia, serif" },
  },
  components: {
    MuiAppBar: {
      styleOverrides: {
        root: {
          background: 'rgba(3, 8, 6, 0.88)',
          backdropFilter: 'blur(12px)',
          borderBottom: '1px solid rgba(109, 255, 140, 0.3)',
          boxShadow: '0 0 20px rgba(109, 255, 140, 0.15), 0 1px 0 rgba(109, 255, 140, 0.3)',
        },
      },
    },
    MuiPaper: {
      styleOverrides: {
        root: {
          background: 'rgba(3, 8, 6, 0.82)',
          backdropFilter: 'blur(12px) saturate(1.2)',
          border: '1px solid rgba(109, 255, 140, 0.18)',
          boxShadow: '0 0 12px rgba(109, 255, 140, 0.1), 0 12px 40px rgba(0,0,0,0.6)',
        },
      },
    },
    MuiButton: {
      styleOverrides: {
        root: {
          borderRadius: 0,
          fontFamily: "'JetBrains Mono', Consolas, monospace",
          textTransform: 'uppercase',
          letterSpacing: '0.08em',
        },
        contained: {
          background: 'rgba(109, 255, 140, 0.12)',
          border: '1px solid rgba(109, 255, 140, 0.5)',
          color: '#6dff8c',
          boxShadow: '0 0 8px rgba(109, 255, 140, 0.2)',
          '&:hover': {
            background: 'rgba(109, 255, 140, 0.22)',
            boxShadow: '0 0 16px rgba(109, 255, 140, 0.4)',
          },
        },
        outlined: {
          borderColor: 'rgba(109, 255, 140, 0.4)',
          color: '#6dff8c',
          '&:hover': {
            borderColor: '#6dff8c',
            boxShadow: '0 0 12px rgba(109, 255, 140, 0.3)',
          },
        },
      },
    },
    MuiChip: {
      styleOverrides: {
        root: {
          borderRadius: 2,
          fontFamily: "'JetBrains Mono', Consolas, monospace",
          fontSize: '0.7rem',
        },
      },
    },
    MuiTab: {
      styleOverrides: {
        root: {
          color: 'rgba(109, 255, 140, 0.55)',
          fontFamily: "'JetBrains Mono', Consolas, monospace",
          '&.Mui-selected': {
            color: '#ffb04a',
            textShadow: '0 0 8px #ffb04a',
          },
        },
      },
    },
    MuiTabs: {
      styleOverrides: {
        indicator: {
          backgroundColor: '#ffb04a',
          boxShadow: '0 0 8px #ffb04a',
        },
      },
    },
    MuiTableRow: {
      styleOverrides: {
        root: {
          '&:hover': {
            background: 'rgba(109, 255, 140, 0.06) !important',
          },
        },
      },
    },
    MuiInputBase: {
      styleOverrides: {
        root: {
          fontFamily: "'JetBrains Mono', Consolas, monospace",
        },
      },
    },
  },
});

export default cyberpunkTheme;
