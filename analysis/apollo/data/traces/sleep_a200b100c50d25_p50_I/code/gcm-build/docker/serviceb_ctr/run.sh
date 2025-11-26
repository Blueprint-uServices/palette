#!/bin/bash

WORKSPACE_NAME="serviceb_ctr"
WORKSPACE_DIR=$(pwd)

usage() { 
	echo "Usage: $0 [-h]" 1>&2
	echo "  Required environment variables:"
	
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		echo "    JAEGER_DIAL_ADDR (missing)"
	else
		echo "    JAEGER_DIAL_ADDR=$JAEGER_DIAL_ADDR"
	fi
	if [ -z "${SERVICEB_HTTP_BIND_ADDR+x}" ]; then
		echo "    SERVICEB_HTTP_BIND_ADDR (missing)"
	else
		echo "    SERVICEB_HTTP_BIND_ADDR=$SERVICEB_HTTP_BIND_ADDR"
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


serviceb_proc() {
	cd $WORKSPACE_DIR
	
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		if ! jaeger_dial_addr; then
			return $?
		fi
	fi

	if [ -z "${SERVICEB_HTTP_BIND_ADDR+x}" ]; then
		if ! serviceb_http_bind_addr; then
			return $?
		fi
	fi

	run_serviceb_proc() {
		
        cd serviceb_proc
        ./serviceb_proc --jaeger.dial_addr=$JAEGER_DIAL_ADDR --serviceb.http.bind_addr=$SERVICEB_HTTP_BIND_ADDR &
        SERVICEB_PROC=$!
        return $?

	}

	if run_serviceb_proc; then
		if [ -z "${SERVICEB_PROC+x}" ]; then
			echo "${WORKSPACE_NAME} error starting serviceb_proc: function serviceb_proc did not set SERVICEB_PROC"
			return 1
		else
			echo "${WORKSPACE_NAME} started serviceb_proc"
			return 0
		fi
	else
		exitcode=$?
		echo "${WORKSPACE_NAME} aborting serviceb_proc due to exitcode ${exitcode} from serviceb_proc"
		return $exitcode
	fi
}


run_all() {
	echo "Running serviceb_ctr"

	# Check that all necessary environment variables are set
	echo "Required environment variables:"
	missing_vars=0
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		echo "  JAEGER_DIAL_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  JAEGER_DIAL_ADDR=$JAEGER_DIAL_ADDR"
	fi
	
	if [ -z "${SERVICEB_HTTP_BIND_ADDR+x}" ]; then
		echo "  SERVICEB_HTTP_BIND_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  SERVICEB_HTTP_BIND_ADDR=$SERVICEB_HTTP_BIND_ADDR"
	fi
		

	if [ "$missing_vars" -gt 0 ]; then
		echo "Aborting due to missing environment variables"
		return 1
	fi

	serviceb_proc
	
	wait
}

run_all
