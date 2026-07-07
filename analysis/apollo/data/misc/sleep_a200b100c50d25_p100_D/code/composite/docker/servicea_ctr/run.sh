#!/bin/bash

WORKSPACE_NAME="servicea_ctr"
WORKSPACE_DIR=$(pwd)

usage() { 
	echo "Usage: $0 [-h]" 1>&2
	echo "  Required environment variables:"
	
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		echo "    JAEGER_DIAL_ADDR (missing)"
	else
		echo "    JAEGER_DIAL_ADDR=$JAEGER_DIAL_ADDR"
	fi
	if [ -z "${SERVICEA_HTTP_BIND_ADDR+x}" ]; then
		echo "    SERVICEA_HTTP_BIND_ADDR (missing)"
	else
		echo "    SERVICEA_HTTP_BIND_ADDR=$SERVICEA_HTTP_BIND_ADDR"
	fi
	if [ -z "${SERVICEB_HTTP_DIAL_ADDR+x}" ]; then
		echo "    SERVICEB_HTTP_DIAL_ADDR (missing)"
	else
		echo "    SERVICEB_HTTP_DIAL_ADDR=$SERVICEB_HTTP_DIAL_ADDR"
	fi
	if [ -z "${SERVICEC_HTTP_DIAL_ADDR+x}" ]; then
		echo "    SERVICEC_HTTP_DIAL_ADDR (missing)"
	else
		echo "    SERVICEC_HTTP_DIAL_ADDR=$SERVICEC_HTTP_DIAL_ADDR"
	fi
	if [ -z "${SERVICED_HTTP_DIAL_ADDR+x}" ]; then
		echo "    SERVICED_HTTP_DIAL_ADDR (missing)"
	else
		echo "    SERVICED_HTTP_DIAL_ADDR=$SERVICED_HTTP_DIAL_ADDR"
	fi
		
	exit 1; 
}

while getopts "h" flag; do
	case $flag in
		*)
		usage
		;;
	esac
done


servicea_proc() {
	cd $WORKSPACE_DIR
	
	if [ -z "${SERVICEB_HTTP_DIAL_ADDR+x}" ]; then
		if ! serviceb_http_dial_addr; then
			return $?
		fi
	fi

	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		if ! jaeger_dial_addr; then
			return $?
		fi
	fi

	if [ -z "${SERVICEC_HTTP_DIAL_ADDR+x}" ]; then
		if ! servicec_http_dial_addr; then
			return $?
		fi
	fi

	if [ -z "${SERVICED_HTTP_DIAL_ADDR+x}" ]; then
		if ! serviced_http_dial_addr; then
			return $?
		fi
	fi

	if [ -z "${SERVICEA_HTTP_BIND_ADDR+x}" ]; then
		if ! servicea_http_bind_addr; then
			return $?
		fi
	fi

	run_servicea_proc() {
		
        cd servicea_proc
        ./servicea_proc --serviceb.http.dial_addr=$SERVICEB_HTTP_DIAL_ADDR --jaeger.dial_addr=$JAEGER_DIAL_ADDR --servicec.http.dial_addr=$SERVICEC_HTTP_DIAL_ADDR --serviced.http.dial_addr=$SERVICED_HTTP_DIAL_ADDR --servicea.http.bind_addr=$SERVICEA_HTTP_BIND_ADDR &
        SERVICEA_PROC=$!
        return $?

	}

	if run_servicea_proc; then
		if [ -z "${SERVICEA_PROC+x}" ]; then
			echo "${WORKSPACE_NAME} error starting servicea_proc: function servicea_proc did not set SERVICEA_PROC"
			return 1
		else
			echo "${WORKSPACE_NAME} started servicea_proc"
			return 0
		fi
	else
		exitcode=$?
		echo "${WORKSPACE_NAME} aborting servicea_proc due to exitcode ${exitcode} from servicea_proc"
		return $exitcode
	fi
}


run_all() {
	echo "Running servicea_ctr"

	# Check that all necessary environment variables are set
	echo "Required environment variables:"
	missing_vars=0
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		echo "  JAEGER_DIAL_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  JAEGER_DIAL_ADDR=$JAEGER_DIAL_ADDR"
	fi
	
	if [ -z "${SERVICEA_HTTP_BIND_ADDR+x}" ]; then
		echo "  SERVICEA_HTTP_BIND_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  SERVICEA_HTTP_BIND_ADDR=$SERVICEA_HTTP_BIND_ADDR"
	fi
	
	if [ -z "${SERVICEB_HTTP_DIAL_ADDR+x}" ]; then
		echo "  SERVICEB_HTTP_DIAL_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  SERVICEB_HTTP_DIAL_ADDR=$SERVICEB_HTTP_DIAL_ADDR"
	fi
	
	if [ -z "${SERVICEC_HTTP_DIAL_ADDR+x}" ]; then
		echo "  SERVICEC_HTTP_DIAL_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  SERVICEC_HTTP_DIAL_ADDR=$SERVICEC_HTTP_DIAL_ADDR"
	fi
	
	if [ -z "${SERVICED_HTTP_DIAL_ADDR+x}" ]; then
		echo "  SERVICED_HTTP_DIAL_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  SERVICED_HTTP_DIAL_ADDR=$SERVICED_HTTP_DIAL_ADDR"
	fi
		

	if [ "$missing_vars" -gt 0 ]; then
		echo "Aborting due to missing environment variables"
		return 1
	fi

	servicea_proc
	
	wait
}

run_all
