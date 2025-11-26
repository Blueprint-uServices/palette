#!/bin/bash

WORKSPACE_NAME="servicec_ctr"
WORKSPACE_DIR=$(pwd)

usage() { 
	echo "Usage: $0 [-h]" 1>&2
	echo "  Required environment variables:"
	
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		echo "    JAEGER_DIAL_ADDR (missing)"
	else
		echo "    JAEGER_DIAL_ADDR=$JAEGER_DIAL_ADDR"
	fi
	if [ -z "${SERVICEC_HTTP_BIND_ADDR+x}" ]; then
		echo "    SERVICEC_HTTP_BIND_ADDR (missing)"
	else
		echo "    SERVICEC_HTTP_BIND_ADDR=$SERVICEC_HTTP_BIND_ADDR"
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


servicec_proc() {
	cd $WORKSPACE_DIR
	
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		if ! jaeger_dial_addr; then
			return $?
		fi
	fi

	if [ -z "${SERVICEC_HTTP_BIND_ADDR+x}" ]; then
		if ! servicec_http_bind_addr; then
			return $?
		fi
	fi

	run_servicec_proc() {
		
        cd servicec_proc
        ./servicec_proc --jaeger.dial_addr=$JAEGER_DIAL_ADDR --servicec.http.bind_addr=$SERVICEC_HTTP_BIND_ADDR &
        SERVICEC_PROC=$!
        return $?

	}

	if run_servicec_proc; then
		if [ -z "${SERVICEC_PROC+x}" ]; then
			echo "${WORKSPACE_NAME} error starting servicec_proc: function servicec_proc did not set SERVICEC_PROC"
			return 1
		else
			echo "${WORKSPACE_NAME} started servicec_proc"
			return 0
		fi
	else
		exitcode=$?
		echo "${WORKSPACE_NAME} aborting servicec_proc due to exitcode ${exitcode} from servicec_proc"
		return $exitcode
	fi
}


run_all() {
	echo "Running servicec_ctr"

	# Check that all necessary environment variables are set
	echo "Required environment variables:"
	missing_vars=0
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		echo "  JAEGER_DIAL_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  JAEGER_DIAL_ADDR=$JAEGER_DIAL_ADDR"
	fi
	
	if [ -z "${SERVICEC_HTTP_BIND_ADDR+x}" ]; then
		echo "  SERVICEC_HTTP_BIND_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  SERVICEC_HTTP_BIND_ADDR=$SERVICEC_HTTP_BIND_ADDR"
	fi
		

	if [ "$missing_vars" -gt 0 ]; then
		echo "Aborting due to missing environment variables"
		return 1
	fi

	servicec_proc
	
	wait
}

run_all
