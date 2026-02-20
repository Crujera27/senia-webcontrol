class DashboardManager {
    constructor() {
        this.ws = null;
        this.reconnectInterval = 5000;
        this.reconnectTimer = null;
        this.previousIncidents = [];
        this.acknowledgedIncidents = new Set();
        this.isMuted = localStorage.getItem('alertMuted') === 'true';
        this.alarmAudio = null;
        this.voiceAudio = null;
        this.wsAlarmAudio = null;
        this.voiceInterval = null;
        this.classrooms = new Set();
        this.selectedClassroom = '';
        this.isInitialLoad = true;
        
        this.init();
    }

    init() {
        this.setupAudio();
        this.updateMuteButton();
        this.setupClassroomFilter();
        // Add all classrooms from runners
        if (window.allClassrooms) {
            window.allClassrooms.forEach(classroom => this.classrooms.add(classroom));
            this.updateClassroomOptions();
        }
        this.connectWebSocket();
        this.setupEventListeners();
    }

    setupAudio() {
        this.alarmAudio = document.getElementById('alarm-sound');
        this.voiceAudio = new Audio('/static/voiceAlarm.mp3');
        this.voiceAudio.onended = () => {
            this.alarmAudio.volume = 1;
        };
        this.wsAlarmAudio = new Audio('/static/webSocketAlarm.mp3');
        this.wsAlarmAudio.loop = true;
    }

    setupEventListeners() {
        window.addEventListener('beforeunload', () => {
            if (this.ws) {
                this.ws.close();
            }
        });
        this.startQueueStatusUpdates();
    }

    startQueueStatusUpdates() {
        this.updateQueueStatus();
        setInterval(() => this.updateQueueStatus(), 10000); // Update every 10 seconds
    }

    async updateQueueStatus() {
        try {
            const response = await fetch('/api/admin/queue/status');
            if (response.ok) {
                const data = await response.json();
                document.getElementById('stat-queued-runners').textContent = data.queued_runners;
            }
        } catch (error) {
            console.log('Failed to fetch queue status:', error);
        }
    }

    setupClassroomFilter() {
        const select = document.getElementById('classroom-filter');
        select.addEventListener('change', (e) => {
            this.selectedClassroom = e.target.value;
            this.updateIncidentsTable(this.previousIncidents);
        });
    }

    updateMuteButton() {
        const muteIcon = document.getElementById('mute-icon');
        const muteText = document.getElementById('mute-text');
        if (this.isMuted) {
            muteIcon.className = 'fas fa-volume-mute';
            muteText.textContent = 'Unmute';
        } else {
            muteIcon.className = 'fas fa-volume-up';
            muteText.textContent = 'Mute';
        }
    }

    toggleMute() {
        this.isMuted = !this.isMuted;
        localStorage.setItem('alertMuted', this.isMuted);
        this.updateMuteButton();
        if (this.isMuted && this.alarmAudio) {
            this.alarmAudio.pause();
            this.alarmAudio.currentTime = 0;
        }
        if (this.isMuted && this.voiceAudio) {
            this.voiceAudio.pause();
            this.voiceAudio.currentTime = 0;
        }
        if (this.isMuted && this.wsAlarmAudio) {
            this.wsAlarmAudio.pause();
            this.wsAlarmAudio.currentTime = 0;
        }
        if (this.isMuted && this.voiceInterval) {
            clearInterval(this.voiceInterval);
            this.voiceInterval = null;
        }
        document.getElementById('ack-btn').style.display = 'none';
    }

    acknowledgeAlert() {
        if (this.alarmAudio) {
            this.alarmAudio.pause();
            this.alarmAudio.currentTime = 0;
        }
        if (this.voiceAudio) {
            this.voiceAudio.pause();
            this.voiceAudio.currentTime = 0;
        }
        if (this.voiceInterval) {
            clearInterval(this.voiceInterval);
            this.voiceInterval = null;
        }
        document.querySelectorAll('.new-incident').forEach(row => {
            const incidentId = row.getAttribute('data-incident-id');
            if (incidentId) {
                this.acknowledgedIncidents.add(incidentId);
            }
            row.classList.remove('new-incident');
        });
        document.getElementById('ack-btn').style.display = 'none';
    }

    acknowledgeWsAlert() {
        if (this.wsAlarmAudio) {
            this.wsAlarmAudio.pause();
            this.wsAlarmAudio.currentTime = 0;
        }
        document.getElementById('ws-ack-btn').style.display = 'none';
    }

    extractClassroom(hostname) {
        const parts = hostname.split('-');
        return parts.length > 1 ? parts[0] : hostname;
    }

    updateClassroomOptions() {
        const select = document.getElementById('classroom-filter');
        const currentValue = select.value;
        // Clear existing options except "All Classrooms"
        while (select.options.length > 1) {
            select.remove(1);
        }
        // Add sorted classrooms
        const sortedClassrooms = Array.from(this.classrooms).sort();
        sortedClassrooms.forEach(classroom => {
            const option = document.createElement('option');
            option.value = classroom;
            option.textContent = classroom;
            select.appendChild(option);
        });
        // Restore selected value if it still exists
        if (sortedClassrooms.includes(currentValue)) {
            select.value = currentValue;
        }
    }

    playAlertSound() {
        if (this.isMuted) return;
        
        this.alarmAudio.volume = 1; // ensure full volume
        this.alarmAudio.play().catch(err => {
            console.log('Could not play alert sound:', err);
        });
        this.voiceAudio.play().catch(err => {
            console.log('Could not play voice alert:', err);
        });
        this.alarmAudio.volume = 0.3; // lower volume for voice
        
        if (!this.voiceInterval) {
            this.voiceInterval = setInterval(() => {
                this.alarmAudio.volume = 0.3; // lower volume
                this.voiceAudio.currentTime = 0;
                this.voiceAudio.play().catch(err => {
                    console.log('Could not play voice alert:', err);
                });
            }, 30000); // 30 seconds
        }
        
        document.getElementById('ack-btn').style.display = 'inline-flex';
    }

    connectWebSocket() {
        const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        const wsUrl = `${protocol}//${window.location.host}/ws/incidents`;
        
        this.ws = new WebSocket(wsUrl);
        
        this.ws.onopen = () => {
            console.log('WebSocket connected');
            document.getElementById('ws-status').className = 'tag is-success';
            if (this.reconnectTimer) {
                clearTimeout(this.reconnectTimer);
                this.reconnectTimer = null;
            }
            if (this.wsAlarmAudio) {
                this.wsAlarmAudio.pause();
                this.wsAlarmAudio.currentTime = 0;
            }
            document.getElementById('ws-ack-btn').style.display = 'none';
        };
        
        this.ws.onmessage = (event) => {
            const data = JSON.parse(event.data);
            this.handleWebSocketMessage(data);
        };
        
        this.ws.onerror = (error) => {
            console.error('WebSocket error:', error);
            document.getElementById('ws-status').className = 'tag is-danger';
        };
        
        this.ws.onclose = () => {
            console.log('WebSocket disconnected, reconnecting...');
            document.getElementById('ws-status').className = 'tag is-warning';
            this.reconnectTimer = setTimeout(() => this.connectWebSocket(), this.reconnectInterval);
            if (!this.isMuted && this.wsAlarmAudio) {
                this.wsAlarmAudio.play().catch(err => {
                    console.log('Could not play ws alert:', err);
                });
                document.getElementById('ws-ack-btn').style.display = 'inline-flex';
            }
        };
    }

    handleWebSocketMessage(data) {
        const incidents = data.incidents || [];
        const stats = data.stats;
        
        // Collect classrooms from incidents
        incidents.forEach(incident => {
            const classroom = this.extractClassroom(incident.runner_hostname);
            this.classrooms.add(classroom);
        });
        this.updateClassroomOptions();
        
        if (stats) {
            document.getElementById('stat-total-runners').textContent = stats.total_runners;
            document.getElementById('stat-active-runners').textContent = stats.active_runners;
            document.getElementById('stat-queued-runners').textContent = stats.queued_runners;
            document.getElementById('stat-blocked-requests').textContent = stats.blocked_requests;
        }
        
        const newUnacknowledgedIncidents = incidents.filter(incident => 
            !this.acknowledgedIncidents.has(incident.block_id) &&
            !this.previousIncidents.some(prev => prev.block_id === incident.block_id)
        );
        
        const hasNewIncidents = newUnacknowledgedIncidents.length > 0 && !this.isInitialLoad;
        
        this.updateIncidentsTable(incidents);
        
        if (hasNewIncidents) {
            this.playAlertSound();
        }
        
        this.previousIncidents = incidents;
        this.isInitialLoad = false;
    }

    updateIncidentsTable(incidents) {
        const tbody = document.getElementById('incidents-tbody');
        tbody.innerHTML = '';
        
        const filteredIncidents = this.selectedClassroom ? 
            incidents.filter(incident => this.extractClassroom(incident.runner_hostname) === this.selectedClassroom) : 
            incidents;
        
        filteredIncidents.forEach((incident) => {
            const row = document.createElement('tr');
            row.setAttribute('data-incident-id', incident.block_id);
            
            const isNewIncident = !this.acknowledgedIncidents.has(incident.block_id) && 
                !this.previousIncidents.some(prev => prev.block_id === incident.block_id);
            if (isNewIncident) {
                row.className = 'new-incident';
            }
            
            const timeCell = document.createElement('td');
            timeCell.textContent = new Date(incident.blocked_at).toLocaleString('sv-SE');
            row.appendChild(timeCell);
            
            const runnerCell = document.createElement('td');
            runnerCell.innerHTML = `<strong>${incident.runner_hostname}</strong>`;
            row.appendChild(runnerCell);
            
            const domainCell = document.createElement('td');
            domainCell.innerHTML = `<code>${incident.hostname}</code>`;
            row.appendChild(domainCell);
            
            const usersCell = document.createElement('td');
            if (incident.active_users) {
                const users = incident.active_users.split(',');
                users.forEach(user => {
                    const span = document.createElement('span');
                    span.className = 'tag is-info is-light';
                    span.textContent = user;
                    usersCell.appendChild(span);
                    usersCell.appendChild(document.createTextNode(' '));
                });
            } else {
                const span = document.createElement('span');
                span.className = 'tag is-light';
                span.textContent = 'No users';
                usersCell.appendChild(span);
            }
            row.appendChild(usersCell);
            
            const ipCell = document.createElement('td');
            ipCell.textContent = incident.client_ip;
            row.appendChild(ipCell);
            
            const actionsCell = document.createElement('td');
            const btn = document.createElement('button');
            btn.className = 'button is-small is-info';
            btn.onclick = function() { viewRunner(incident.runner_hostname); };
            btn.innerHTML = '<span class="icon"><i class="fas fa-eye"></i></span><span>View</span>';
            actionsCell.appendChild(btn);
            row.appendChild(actionsCell);
            
            tbody.appendChild(row);
        });
    }
}

function viewRunner(hostname) {
    const rows = document.querySelectorAll('table tbody tr');
    for (const row of rows) {
        const hostnameCell = row.querySelector('td strong');
        if (hostnameCell && hostnameCell.textContent === hostname) {
            const link = row.querySelector('a[href^="/admin/runner"]');
            if (link) {
                window.location.href = link.href;
                return;
            }
        }
    }
    alert('Runner not found in current list. Please use the Runner Status section below.');
}

let dashboardManager;
document.addEventListener('DOMContentLoaded', () => {
    dashboardManager = new DashboardManager();
});

function toggleMute() {
    if (dashboardManager) {
        dashboardManager.toggleMute();
    }
}

function acknowledgeAlert() {
    if (dashboardManager) {
        dashboardManager.acknowledgeAlert();
    }
}

function acknowledgeWsAlert() {
    if (dashboardManager) {
        dashboardManager.acknowledgeWsAlert();
    }
}
