// Minimal visualizer for topology JSON using Cytoscape.js
let topology = null;

function truncate(s, n){
  if (!s) return '';
  if (s.length <= n) return s;
  return s.slice(0, n-1) + '…';
}

const fileInput = document.getElementById('fileInput');
const serviceSelect = document.getElementById('serviceSelect');
const apiSelect = document.getElementById('apiSelect');
const viewSelect = document.getElementById('viewSelect');
const renderBtn = document.getElementById('renderBtn');
const info = document.getElementById('info');
const graphDiv = document.getElementById('graph');

fileInput.addEventListener('change', (ev) => {
  const f = ev.target.files[0];
  if (!f) return;
  const reader = new FileReader();
  reader.onload = () => {
    try {
      topology = JSON.parse(reader.result);
    } catch (e) {
      info.textContent = 'Invalid JSON: ' + e;
      return;
    }
    populateServiceApi();
    info.textContent = `Loaded topology: ${topology.services?.length ?? topology.Services?.length ?? 0} services`;
  };
  reader.readAsText(f);
});

function populateServiceApi(){
  // handle both camelCase and Pascal JSON variants
  const services = topology.services || topology.Services || [];
  serviceSelect.innerHTML = '';
  apiSelect.innerHTML = '';
  services.forEach((s, si) => {
    const opt = document.createElement('option'); opt.value = si; opt.textContent = s.name || s.Name || `service-${si}`; serviceSelect.appendChild(opt);
  });
  serviceSelect.addEventListener('change', ()=> populateApis());
  populateApis();
}

function populateApis(){
  const services = topology.services || topology.Services || [];
  const sIndex = serviceSelect.value || 0;
  const service = services[sIndex];
  const apis = service?.apis || service?.APIs || [];
  apiSelect.innerHTML = '';
  apis.forEach((a, ai)=>{ const opt=document.createElement('option'); opt.value=ai; opt.textContent = a.name||a.Name||`api-${ai}`; apiSelect.appendChild(opt); });
}

renderBtn.addEventListener('click', ()=>{
  if (!topology){ info.textContent = 'No topology loaded'; return; }
  const services = topology.services || topology.Services || [];
  const sIndex = parseInt(serviceSelect.value||0,10);
  const aIndex = parseInt(apiSelect.value||0,10);
  const service = services[sIndex];
  const api = (service?.apis || service?.APIs || [])[aIndex];
  if (!api){ info.textContent = 'No API selected'; return; }
  const view = viewSelect.value;
  if (view === 'pfa') renderPFA(api);
  else renderGCM(api);
});

function clearGraph(){ graphDiv.innerHTML=''; }

function renderPFA(api){
  clearGraph();
  info.textContent = `Rendering PFA for ${api.name || api.Name}`;
  const states = api.pfa || api.PFA || [];
  const elements = [];
  // nodes (store fullLabel and use truncated label for display)
  states.forEach((s, idx)=>{
    const full = s.id||s.ID||('s'+idx);

    const extractDisplay = (str) => {
      const matches = [...str.matchAll(/Service([A-Z])Server/g)];
      return matches.length
          ? matches.map(m => m[1]).join('||')
          : truncate(str, 22);
    };

    const display = extractDisplay(full);
    elements.push({ data: { id: full, label: display, fullLabel: full, count: s.count||s.Count||0 } });
  });
  // edges: transitions
  states.forEach((s)=>{
    const sid = s.id||s.ID;
    (s.transitions||s.Transitions||[]).forEach(t=>{
      const dest = t.destination || t.NextState;
      elements.push({ data: { id: sid+ '->' + dest, source: sid, target: dest, label: (t.probability||t.Probability||0).toFixed(5) } });
    });
  });

  const cy = cytoscape({ container: graphDiv, elements: elements, style: [
    { selector: 'node', style: {
        'background-color': '#ffffff',
        'border-width': 2,
        'border-color': '#000000',
        'border-opacity': 1,
        'label': 'data(label)',
        'color':'#000000',
        'text-valign':'center',
        'text-halign':'center',
        'text-wrap':'ellipsis',
        'text-max-width': 120,
        'font-size': 12,
        'width':'mapData(count, 0, 100, 30, 80)','height':'mapData(count, 0, 100, 30, 80)','shape':'ellipse'
    } },
    { selector: 'edge', style: { 'width': 2, 'line-color': '#000000', 'target-arrow-color': '#000000', 'target-arrow-shape': 'triangle', 'curve-style': 'bezier', 'label': 'data(label)', 'font-size': 10, 'text-rotation':'0', 'text-background-color':'#ffffff', 'text-background-opacity':0.9, 'text-background-padding':'3px', 'text-background-shape':'roundrectangle' } }
  ], layout: { name: 'breadthfirst', directed: true, padding: 10 } });
  // click handler: show node details
  cy.on('tap', 'node', function(evt){
    const node = evt.target;
    const label = node.data('fullLabel') || node.data('label');
    const count = node.data('count');
    info.textContent = `Node: ${label} — count: ${count}`;
  });
  // tooltip on hover
  const tooltip = document.getElementById('vizTooltip');
  cy.on('mouseover', 'node', function(evt){
    const node = evt.target;
    const full = node.data('fullLabel') || node.data('label');
    tooltip.textContent = full;
    tooltip.style.display = 'block';
    const pos = node.renderedPosition();
    // position relative to graphDiv
    const rect = graphDiv.getBoundingClientRect();
    tooltip.style.left = (rect.left + pos.x + 12) + 'px';
    tooltip.style.top = (rect.top + pos.y - 12) + 'px';
  });
  cy.on('mouseout', 'node', function(){ tooltip.style.display='none'; });
  window.currentCy = cy;
}

function renderGCM(api){
  clearGraph();
  info.textContent = `Rendering GCM for ${api.name || api.Name}`;
  const nodes = api.gcm || api.GCM || [];
  const elements = [];
  nodes.forEach((n, idx)=>{ const full = n.name||n.Name||('n'+idx); elements.push({ data: { id: full, label: truncate(full, 24), fullLabel: full } }); });
  nodes.forEach((n)=>{
    const src = n.name || n.Name;
    (n.causallinks || n.Links || []).forEach(l=>{
      const tgt = l.link || l.Target || l.target;
      const prob = l.probability || l.Probability || 0;
      elements.push({ data: { id: src + '->' + tgt, source: src, target: tgt, label: (prob).toString() } });
    });
  });

  const cy = cytoscape({ container: graphDiv, elements: elements, style: [
    { selector: 'node', style: { 'background-color': '#7b61ff', 'label': 'data(label)', 'color':'#0b1720', 'text-valign':'center','text-halign':'center','text-wrap':'ellipsis','text-max-width':140,'font-size':12,'width':60,'height':60,'shape':'ellipse'} },
    { selector: 'edge', style: { 'width': 2, 'line-color': '#a89bff', 'target-arrow-color': '#a89bff', 'target-arrow-shape': 'triangle', 'curve-style': 'bezier', 'label': 'data(label)', 'font-size': 10, 'text-rotation':'0', 'text-background-color':'#f0f0f0', 'text-background-opacity':0.9, 'text-background-padding':'3px', 'text-background-shape':'roundrectangle' } }
  ], layout: { name: 'cose' } });
  cy.on('tap', 'node', function(evt){
    const node = evt.target;
    const label = node.data('label');
    info.textContent = `Node: ${label}`;
  });
  const tooltip2 = document.getElementById('vizTooltip');
  cy.on('mouseover', 'node', function(evt){
    const node = evt.target;
    tooltip2.textContent = node.data('fullLabel') || node.data('label');
    tooltip2.style.display = 'block';
    const pos = node.renderedPosition();
    const rect = graphDiv.getBoundingClientRect();
    tooltip2.style.left = (rect.left + pos.x + 12) + 'px';
    tooltip2.style.top = (rect.top + pos.y - 12) + 'px';
  });
  cy.on('mouseout', 'node', function(){ tooltip2.style.display='none'; });
  window.currentCy = cy;
}

// Small shim: prevent errors if no cytoscape layout plugin available
// If dagre not present, fallback to grid
if (typeof cytoscape !== 'undefined' && !cytoscape.jar) {
  // no-op; cytoscape provides several layouts by default
}







