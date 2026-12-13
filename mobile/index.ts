// The app's entry (package.json "main"). A start in the background with no UI
// (the widget refresh task) loads this bundle but never renders a route, so
// app/_layout.tsx is not evaluated then; the notification handler and the
// background task are registered here, while the bundle loads (TaskManager
// unregisters a task it finds undefined). Then Expo Router as usual.
import '@/services/register';
import 'expo-router/entry';
