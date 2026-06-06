import { ApolloProvider } from '@apollo/client';
import React from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router';

import App from './App';
import apolloClient from './apollo';
import Themer from './components/Themer';
import cyberpunkTheme from './themes/Cyberpunk';
import { defaultLightTheme } from './themes/index';
import './themes/highlight-theme.scss';
import './styles/cyberpunk.css';

const root = createRoot(document.getElementById('root') as HTMLElement);
root.render(
  <ApolloProvider client={apolloClient}>
    <BrowserRouter>
      <Themer lightTheme={defaultLightTheme} darkTheme={cyberpunkTheme}>
        <App />
      </Themer>
    </BrowserRouter>
  </ApolloProvider>
);
