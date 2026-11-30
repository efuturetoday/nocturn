/**
 * One agent run, read-only: the route carries `data: { kind: 'agent' }`, which makes the chat page
 * show a back button to Automations and no composer (ChatPage `readOnly`). The transcript streams live
 * while the run goes.
 */
export { ChatPage as RunPage } from '../chat/chat.page';
