/** Personal spreadsheet UI. Copy this script into Extensions > Apps Script. */
function onOpen() {
  SpreadsheetApp.getUi().createMenu('Личные траты')
    .addItem('Создать листы с примером', 'setupSheets')
    .addItem('Адрес API', 'configureAPI')
    .addItem('Регистрация', 'registerUser')
    .addItem('Войти', 'loginUser')
    .addSeparator()
    .addItem('Отправить новые строки', 'syncRows')
    .addItem('Получить отчёт', 'loadReport')
    .addItem('Включить отправку при редактировании', 'installEditTrigger')
    .addItem('Выключить автоматическую отправку', 'removeEditTriggers')
    .addItem('Выйти', 'logoutUser').addToUi();
}
function setupSheets() {
  const ss = SpreadsheetApp.getActive();
  const definitions = {
    Transactions: [['amount', 'category', 'description', 'date', 'status'], [450, 'food', 'Обед', '2026-01-10', '']],
    Budgets: [['category', 'limit', 'status'], ['food', 5000, '']],
    Settings: [['from', 'to'], ['2026-01-01', '2026-01-31']],
    Report: [['category', 'total', 'budget', 'budget_percent']]
  };
  Object.keys(definitions).forEach(function (name) {
    let sheet = ss.getSheetByName(name);
    if (sheet && sheet.getLastRow()) return; // Never overwrite existing user data.
    sheet = sheet || ss.insertSheet(name);
    const rows = definitions[name];
    sheet.getRange(1, 1, rows.length, rows[0].length).setValues(rows);
    sheet.setFrozenRows(1);
    sheet.autoResizeColumns(1, rows[0].length);
  });
  ss.toast('Листы созданы. Укажите API и войдите через меню.');
}
function configureAPI() {
  const answer = SpreadsheetApp.getUi().prompt('API Gateway', 'Публичный HTTPS-адрес, например https://finance.example.com', SpreadsheetApp.getUi().ButtonSet.OK_CANCEL);
  if (answer.getSelectedButton() !== SpreadsheetApp.getUi().Button.OK) return;
  const url = answer.getResponseText().trim().replace(/\/+$/, '');
  if (!/^https:\/\/[^\s/]+(?:\/[^\s]*)?$/.test(url)) throw new Error('Требуется публичный HTTPS-адрес. localhost недоступен из Google.');
  PropertiesService.getUserProperties().setProperty('API_URL', url);
}
function registerUser() { authenticate_('/auth/register'); }
function loginUser() { authenticate_('/auth/login'); }
function logoutUser() { PropertiesService.getUserProperties().deleteProperty('JWT'); }
function authenticate_(path) {
  const ui = SpreadsheetApp.getUi();
  const email = ui.prompt('Email', 'Email пользователя', ui.ButtonSet.OK_CANCEL);
  if (email.getSelectedButton() !== ui.Button.OK) return;
  // The dialog is visible on screen. The password is never saved in a cell or property.
  const password = ui.prompt('Пароль', '10–72 байта. Ввод виден в этом диалоге.', ui.ButtonSet.OK_CANCEL);
  if (password.getSelectedButton() !== ui.Button.OK) return;
  const response = request_(path, 'post', {email: email.getResponseText(), password: password.getResponseText()}, true);
  PropertiesService.getUserProperties().setProperty('JWT', response.access_token);
  ui.alert('Авторизация выполнена. Токен действует ' + response.expires_in + ' секунд.');
}
function request_(path, method, body, anonymous) {
  const props = PropertiesService.getUserProperties();
  const base = props.getProperty('API_URL');
  if (!base) throw new Error('Сначала укажите адрес API.');
  const options = {method: method, muteHttpExceptions: true, headers: {}};
  if (!anonymous) {
    const token = props.getProperty('JWT');
    if (!token) throw new Error('Сначала войдите через меню.');
    options.headers.Authorization = 'Bearer ' + token;
  }
  if (body !== undefined) { options.contentType = 'application/json'; options.payload = JSON.stringify(body); }
  const response = UrlFetchApp.fetch(base + path, options);
  let data;
  try { data = JSON.parse(response.getContentText()); } catch (_) { throw new Error('API вернул не JSON: HTTP ' + response.getResponseCode()); }
  if (response.getResponseCode() >= 400) {
    if (response.getResponseCode() === 401) props.deleteProperty('JWT');
    throw new Error('HTTP ' + response.getResponseCode() + ': ' + (data.error || 'ошибка API'));
  }
  return data;
}
function syncRows() {
  const lock = LockService.getDocumentLock();
  lock.waitLock(10000);
  try {
    syncSheet_(SpreadsheetApp.getActive().getSheetByName('Budgets'));
    syncSheet_(SpreadsheetApp.getActive().getSheetByName('Transactions'));
  } finally { lock.releaseLock(); }
}
function syncSheet_(sheet) {
  if (!sheet || sheet.getLastRow() < 2) return;
  const transactions = sheet.getName() === 'Transactions';
  const statusColumn = transactions ? 5 : 3;
  const rows = sheet.getDataRange().getValues();
  for (let i = 1; i < rows.length; i++) {
    const row = rows[i];
    if (row[statusColumn - 1]) continue;
    if (transactions ? (!row[0] || !row[1] || !row[3]) : (!row[0] || !row[1])) continue;
    const cell = sheet.getRange(i + 1, statusColumn);
    let body;
    if (transactions) {
      const date = row[3] instanceof Date
        ? Utilities.formatDate(row[3], SpreadsheetApp.getActive().getSpreadsheetTimeZone(), 'yyyy-MM-dd') : String(row[3]);
      body = {amount: Number(row[0]), category: String(row[1]), description: String(row[2] || ''), date: date};
    } else { body = {category: String(row[0]), limit: Number(row[1])}; }
    cell.setValue('PROCESSING'); SpreadsheetApp.flush();
    try {
      const result = request_(transactions ? '/api/transactions' : '/api/budgets', 'post', body);
      cell.setValue(transactions ? 'SENT id=' + result.id : 'SENT');
    } catch (error) {
      // Do not automatically retry uncertain network results: the write may have committed.
      cell.setValue('CHECK: ' + error.message);
    }
  }
}
function loadReport() {
  const ss = SpreadsheetApp.getActive();
  const settings = ss.getSheetByName('Settings');
  if (!settings) throw new Error('Сначала создайте листы.');
  const dates = settings.getRange('A2:B2').getValues()[0].map(function (value) {
    return value instanceof Date ? Utilities.formatDate(value, ss.getSpreadsheetTimeZone(), 'yyyy-MM-dd') : String(value);
  });
  const report = request_('/api/reports/summary?from=' + encodeURIComponent(dates[0]) + '&to=' + encodeURIComponent(dates[1]), 'get');
  const rows = [['category', 'total', 'budget', 'budget_percent']].concat(report.categories.map(function (row) {
    // Text beginning with '=' must not become a spreadsheet formula.
    const category = /^[=+@-]/.test(row.category) ? "'" + row.category : row.category;
    return [category, row.total, row.budget, row.budget_percent];
  }));
  rows.push(['TOTAL', report.grand_total, '', '']);
  const sheet = ss.getSheetByName('Report') || ss.insertSheet('Report');
  sheet.clearContents(); sheet.getRange(1, 1, rows.length, 4).setValues(rows);sheet.autoResizeColumns(1, 4);
}
function installEditTrigger() {
  removeEditTriggers();
  ScriptApp.newTrigger('handleEdit').forSpreadsheet(SpreadsheetApp.getActive()).onEdit().create();
}
function removeEditTriggers() {
  ScriptApp.getProjectTriggers().filter(function (trigger) { return trigger.getHandlerFunction() === 'handleEdit'; })
    .forEach(function (trigger) { ScriptApp.deleteTrigger(trigger); });
}
function handleEdit(event) {
  if (!event || !event.range || event.range.getRow() < 2) return;
  const sheet = event.range.getSheet();
  if (sheet.getName() !== 'Transactions' && sheet.getName() !== 'Budgets') return;
  // An already sent transaction is immutable in this UI. Enter a new row for a new expense.
  if (sheet.getName() === 'Budgets' && event.range.getColumn() < 3) {
    sheet.getRange(event.range.getRow(), 3, event.range.getNumRows(), 1).clearContent();
  }
  syncRows();
}
